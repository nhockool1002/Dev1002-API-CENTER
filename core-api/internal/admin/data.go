// Package admin (data.go) — "Data Browser": cho phép Admin truy cập trực tiếp dữ liệu
// trong schema riêng của từng app (phân tích/khảo sát) và can thiệp (xem/sửa/xoá từng
// dòng, khoá tài khoản user) với dữ liệu vi phạm chính sách — generic cho MỌI app, không
// cần app đó tự khai báo thêm gì, dựa hoàn toàn vào information_schema của Postgres.
//
// An toàn truy vấn động: TÊN bảng/cột luôn được đối chiếu lại với information_schema của
// đúng schema app đó (allowlist thật từ catalog, không tin trực tiếp input của client) rồi
// mới ghép vào câu SQL, và luôn quote bằng pgx.Identifier{...}.Sanitize(). GIÁ TRỊ luôn
// được bind qua $n (chưa bao giờ nối chuỗi).
//
// Cột được đánh dấu "nhạy cảm" (workspaces.SensitiveColumns — VD: kbookmark.mfa_data.data,
// nội dung mã hoá zero-knowledge) không bao giờ trả về giá trị thật, và không cho sửa —
// nhưng dòng chứa nó vẫn xem được (các cột khác) và xoá được nguyên dòng.
package admin

import (
	"strconv"
	"strings"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"dev1002-api-center/core-api/internal/database"
	apperrors "dev1002-api-center/core-api/internal/errors"
	"dev1002-api-center/core-api/internal/response"
	"dev1002-api-center/core-api/internal/workspaces"
)

const sensitiveMask = "••••••• (dữ liệu mã hoá đầu-cuối — không thể xem)"

// labelColumnCandidates — khi 1 cột là khoá ngoại (FK), ta JOIN sang bảng được tham chiếu
// để lấy thêm 1 cột "tên hiển thị" dễ đọc (VD: user_id -> users.display_name), giúp biết
// "của user nào" thay vì chỉ thấy UUID. Thử lần lượt theo thứ tự ưu tiên, dùng cột đầu
// tiên có thật trong bảng đó (generic, không app nào phải tự khai báo).
var labelColumnCandidates = []string{"display_name", "username", "name", "email", "device_id", "title"}

type columnMeta struct {
	Name      string `json:"name"`
	DataType  string `json:"data_type"`
	Sensitive bool   `json:"sensitive"`
}

// fkLabel mô tả 1 khoá ngoại của bảng đang xem, cùng cột "tên hiển thị" đã chọn được trên
// bảng được tham chiếu (rỗng nếu bảng đó không có cột nào phù hợp để hiển thị).
type fkLabel struct {
	Column      string
	RefSchema   string
	RefTable    string
	RefColumn   string
	LabelColumn string
}

// foreignKeyLabels introspect pg_catalog (information_schema) để tìm mọi khoá ngoại của
// bảng, rồi với mỗi khoá ngoại, chọn 1 cột "tên hiển thị" trên bảng được tham chiếu.
func (h *Handlers) foreignKeyLabels(c *fiber.Ctx, schema, table string) ([]fkLabel, error) {
	rows, err := h.DB.Pool.Query(c.Context(), `
		SELECT kcu.column_name, ccu.table_schema, ccu.table_name, ccu.column_name
		FROM information_schema.table_constraints tc
		JOIN information_schema.key_column_usage kcu
			ON tc.constraint_name = kcu.constraint_name AND tc.table_schema = kcu.table_schema
		JOIN information_schema.constraint_column_usage ccu
			ON ccu.constraint_name = tc.constraint_name AND ccu.table_schema = tc.table_schema
		WHERE tc.constraint_type = 'FOREIGN KEY' AND tc.table_schema = $1 AND tc.table_name = $2
		ORDER BY kcu.ordinal_position`, schema, table)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []fkLabel
	for rows.Next() {
		var fk fkLabel
		if err := rows.Scan(&fk.Column, &fk.RefSchema, &fk.RefTable, &fk.RefColumn); err != nil {
			return nil, err
		}
		label, err := h.pickLabelColumn(c, fk.RefSchema, fk.RefTable)
		if err != nil {
			return nil, err
		}
		if label == "" {
			continue
		}
		fk.LabelColumn = label
		out = append(out, fk)
	}
	return out, nil
}

func (h *Handlers) pickLabelColumn(c *fiber.Ctx, schema, table string) (string, error) {
	rows, err := h.DB.Pool.Query(c.Context(), `
		SELECT column_name FROM information_schema.columns WHERE table_schema = $1 AND table_name = $2`, schema, table)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	existing := map[string]bool{}
	for rows.Next() {
		var col string
		if err := rows.Scan(&col); err != nil {
			return "", err
		}
		existing[col] = true
	}
	for _, cand := range labelColumnCandidates {
		if existing[cand] {
			return cand, nil
		}
	}
	return "", nil
}

// applyLabelJoins ghép JOIN cho mọi khoá ngoại tìm được vào 1 câu SELECT đã có sẵn, trả về
// identifier bảng chính (có alias "t" — bắt buộc dùng alias này khi tham chiếu cột bảng
// chính để tránh trùng tên cột với bảng được JOIN, VD cả 2 bảng đều có "created_at") cùng
// đoạn JOIN SQL và đoạn SELECT bổ sung cho các cột "tên hiển thị".
func applyLabelJoins(schema, table string, fkLabels []fkLabel) (mainIdent, joinSQL, extraSelect string) {
	mainIdent = pgx.Identifier{schema, table}.Sanitize() + " t"
	var joins []string
	for i, fk := range fkLabels {
		alias := "fk" + strconv.Itoa(i)
		refIdent := pgx.Identifier{fk.RefSchema, fk.RefTable}.Sanitize() + " " + alias
		joins = append(joins, "LEFT JOIN "+refIdent+" ON t."+pgx.Identifier{fk.Column}.Sanitize()+" = "+alias+"."+pgx.Identifier{fk.RefColumn}.Sanitize())
		labelAlias := fk.Column + "__label"
		extraSelect += ", " + alias + "." + pgx.Identifier{fk.LabelColumn}.Sanitize() + " AS " + pgx.Identifier{labelAlias}.Sanitize()
	}
	if len(joins) > 0 {
		joinSQL = " " + strings.Join(joins, " ")
	}
	return mainIdent, joinSQL, extraSelect
}

// extractLabels tách các giá trị "tên hiển thị" đã JOIN được (cột ảo "<col>__label") ra
// khỏi map dòng dữ liệu thật, gộp vào 1 khoá "_labels" riêng — để frontend biết đây là dữ
// liệu tham khảo (ai đó), không phải cột thật của bảng (không hiển thị như 1 field có thể
// sửa trong Data Browser).
func extractLabels(row map[string]any, fkLabels []fkLabel) {
	labels := map[string]any{}
	for _, fk := range fkLabels {
		key := fk.Column + "__label"
		v, ok := row[key]
		delete(row, key)
		if ok && v != nil {
			labels[fk.Column] = v
		}
	}
	if len(labels) > 0 {
		row["_labels"] = labels
	}
}

type tableMeta struct {
	Table        string       `json:"table"`
	RowCount     int64        `json:"row_count"`
	PKColumn     string       `json:"pk_column"`
	RowActions   bool         `json:"row_actions_supported"`
	HasSensitive bool         `json:"has_sensitive_columns"`
	Columns      []columnMeta `json:"columns"`
}

// ListDataTables — danh sách bảng trong schema riêng của app (đủ cho mục đích phân tích:
// tên bảng, số dòng, cột, bảng nào có cột mã hoá zero-knowledge).
func (h *Handlers) ListDataTables(c *fiber.Ctx) error {
	appCode := c.Params("app_code")
	if _, err := h.appIDByCode(c, appCode); err != nil {
		return response.Fail(c, apperrors.ErrNotFound)
	}
	schema := database.SchemaName(appCode)

	tableRows, err := h.DB.Pool.Query(c.Context(), `
		SELECT table_name FROM information_schema.tables
		WHERE table_schema = $1 AND table_type = 'BASE TABLE' ORDER BY table_name`, schema)
	if err != nil {
		return response.Fail(c, apperrors.ErrInternal)
	}
	var tables []string
	for tableRows.Next() {
		var t string
		if err := tableRows.Scan(&t); err != nil {
			tableRows.Close()
			return response.Fail(c, apperrors.ErrInternal)
		}
		tables = append(tables, t)
	}
	tableRows.Close()

	out := make([]tableMeta, 0, len(tables))
	for _, table := range tables {
		cols, pkCol, err := h.tableSchema(c, schema, table)
		if err != nil {
			return response.Fail(c, apperrors.ErrInternal)
		}
		sensitive := workspaces.SensitiveColumns(appCode, table)
		sensitiveSet := toSet(sensitive)
		hasSensitive := false
		for i := range cols {
			if sensitiveSet[cols[i].Name] {
				cols[i].Sensitive = true
				hasSensitive = true
			}
		}

		var count int64
		ident := pgx.Identifier{schema, table}.Sanitize()
		if err := h.DB.Pool.QueryRow(c.Context(), "SELECT COUNT(*) FROM "+ident).Scan(&count); err != nil {
			return response.Fail(c, apperrors.ErrInternal)
		}

		out = append(out, tableMeta{
			Table: table, RowCount: count, PKColumn: pkCol, RowActions: pkCol != "",
			HasSensitive: hasSensitive, Columns: cols,
		})
	}
	return response.Success(c, "Danh sách bảng dữ liệu.", out)
}

// tableSchema trả về danh sách cột (theo đúng thứ tự khai báo) và tên cột khoá chính
// (rỗng nếu không có đúng 1 cột PK — bảng đó vẫn xem được nhưng không hỗ trợ hành động
// theo từng dòng).
func (h *Handlers) tableSchema(c *fiber.Ctx, schema, table string) ([]columnMeta, string, error) {
	rows, err := h.DB.Pool.Query(c.Context(), `
		SELECT column_name, data_type FROM information_schema.columns
		WHERE table_schema = $1 AND table_name = $2 ORDER BY ordinal_position`, schema, table)
	if err != nil {
		return nil, "", err
	}
	defer rows.Close()
	var cols []columnMeta
	for rows.Next() {
		var c columnMeta
		if err := rows.Scan(&c.Name, &c.DataType); err != nil {
			return nil, "", err
		}
		cols = append(cols, c)
	}

	fullyQualified := pgx.Identifier{schema, table}.Sanitize()
	pkRows, err := h.DB.Pool.Query(c.Context(), `
		SELECT a.attname FROM pg_index i
		JOIN pg_attribute a ON a.attrelid = i.indrelid AND a.attnum = ANY(i.indkey)
		WHERE i.indrelid = $1::regclass AND i.indisprimary`, fullyQualified)
	if err != nil {
		return nil, "", err
	}
	defer pkRows.Close()
	var pkCols []string
	for pkRows.Next() {
		var col string
		if err := pkRows.Scan(&col); err != nil {
			return nil, "", err
		}
		pkCols = append(pkCols, col)
	}
	pkCol := ""
	if len(pkCols) == 1 {
		pkCol = pkCols[0]
	}
	return cols, pkCol, nil
}

func toSet(items []string) map[string]bool {
	m := make(map[string]bool, len(items))
	for _, it := range items {
		m[it] = true
	}
	return m
}

// resolveTable xác thực app_code + table có thật trong catalog (allowlist từ
// information_schema, không tin input client) và trả lại schema/cột/PK/cột nhạy cảm.
func (h *Handlers) resolveTable(c *fiber.Ctx, appCode, table string) (schema, pkCol string, cols []columnMeta, sensitive map[string]bool, aerr *apperrors.AppError) {
	if _, err := h.appIDByCode(c, appCode); err != nil {
		return "", "", nil, nil, apperrors.ErrNotFound
	}
	schema = database.SchemaName(appCode)

	var exists bool
	err := h.DB.Pool.QueryRow(c.Context(), `
		SELECT EXISTS(SELECT 1 FROM information_schema.tables WHERE table_schema=$1 AND table_name=$2 AND table_type='BASE TABLE')`,
		schema, table).Scan(&exists)
	if err != nil {
		return "", "", nil, nil, apperrors.ErrInternal
	}
	if !exists {
		return "", "", nil, nil, apperrors.ErrNotFound
	}

	cols, pkCol, err = h.tableSchema(c, schema, table)
	if err != nil {
		return "", "", nil, nil, apperrors.ErrInternal
	}
	sensitive = toSet(workspaces.SensitiveColumns(appCode, table))
	return schema, pkCol, cols, sensitive, nil
}

func maskRow(row map[string]any, sensitive map[string]bool) map[string]any {
	for col := range sensitive {
		if _, ok := row[col]; ok {
			row[col] = sensitiveMask
		}
	}
	return row
}

// normalizeRow chuyển các kiểu Go mà pgx trả về nhưng encoding/json không tự đọc đúng
// thành dạng văn bản chuẩn — cột UUID mặc định về dạng [16]byte (mảng cố định, KHÔNG phải
// []byte slice nên json không tự base64-encode) nên sẽ in ra thành mảng số nếu không đổi.
func normalizeRow(row map[string]any) map[string]any {
	for col, v := range row {
		if b, ok := v.([16]byte); ok {
			row[col] = uuid.UUID(b).String()
		}
	}
	return row
}

// ListDataRows — SCR Data Browser: danh sách dòng của 1 bảng, phân trang + tìm kiếm tự do
// (ILIKE trên mọi cột, ép kiểu text) để phục vụ phân tích/khảo sát và phát hiện vi phạm.
func (h *Handlers) ListDataRows(c *fiber.Ctx) error {
	appCode := c.Params("app_code")
	table := c.Params("table")
	schema, pkCol, cols, sensitive, aerr := h.resolveTable(c, appCode, table)
	if aerr != nil {
		return response.Fail(c, aerr)
	}

	page := c.QueryInt("page", 1)
	if page < 1 {
		page = 1
	}
	limit := c.QueryInt("limit", 50)
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	q := strings.TrimSpace(c.Query("q"))

	fkLabels, err := h.foreignKeyLabels(c, schema, table)
	if err != nil {
		return response.Fail(c, apperrors.ErrInternal)
	}
	mainIdent, joinSQL, extraSelect := applyLabelJoins(schema, table, fkLabels)

	var args []interface{}
	where := ""
	if q != "" {
		var ors []string
		for _, col := range cols {
			colIdent := "t." + pgx.Identifier{col.Name}.Sanitize()
			ors = append(ors, colIdent+"::text ILIKE $1")
		}
		if len(ors) > 0 {
			args = append(args, "%"+q+"%")
			where = " WHERE " + strings.Join(ors, " OR ")
		}
	}

	var total int64
	if err := h.DB.Pool.QueryRow(c.Context(), "SELECT COUNT(*) FROM "+mainIdent+joinSQL+where, args...).Scan(&total); err != nil {
		return response.Fail(c, apperrors.ErrInternal)
	}

	orderBy := ""
	if pkCol != "" {
		orderBy = " ORDER BY t." + pgx.Identifier{pkCol}.Sanitize() + " DESC"
	}
	args = append(args, limit, (page-1)*limit)
	query := "SELECT t.*" + extraSelect + " FROM " + mainIdent + joinSQL + where + orderBy +
		" LIMIT $" + strconv.Itoa(len(args)-1) + " OFFSET $" + strconv.Itoa(len(args))

	rows, err := h.DB.Pool.Query(c.Context(), query, args...)
	if err != nil {
		return response.Fail(c, apperrors.ErrInternal)
	}
	maps, err := pgx.CollectRows(rows, pgx.RowToMap)
	if err != nil {
		return response.Fail(c, apperrors.ErrInternal)
	}
	for i := range maps {
		maps[i] = maskRow(normalizeRow(maps[i]), sensitive)
		extractLabels(maps[i], fkLabels)
	}

	return response.Success(c, "Danh sách dữ liệu.", fiber.Map{
		"pk_column": pkCol, "columns": cols, "rows": maps, "total": total, "page": page, "limit": limit,
	})
}

// GetDataRow — xem chi tiết 1 dòng (ghi audit log: Admin đã mở xem bản ghi cụ thể nào).
func (h *Handlers) GetDataRow(c *fiber.Ctx) error {
	appCode := c.Params("app_code")
	table := c.Params("table")
	id := c.Params("id")
	schema, pkCol, _, sensitive, aerr := h.resolveTable(c, appCode, table)
	if aerr != nil {
		return response.Fail(c, aerr)
	}
	if pkCol == "" {
		return response.Fail(c, apperrors.New(422, "DATA_NO_PK", "Bảng này không có đúng 1 cột khoá chính, không hỗ trợ xem theo dòng."))
	}

	fkLabels, err := h.foreignKeyLabels(c, schema, table)
	if err != nil {
		return response.Fail(c, apperrors.ErrInternal)
	}
	mainIdent, joinSQL, extraSelect := applyLabelJoins(schema, table, fkLabels)
	pkIdent := "t." + pgx.Identifier{pkCol}.Sanitize()
	rows, err := h.DB.Pool.Query(c.Context(), "SELECT t.*"+extraSelect+" FROM "+mainIdent+joinSQL+" WHERE "+pkIdent+" = $1", id)
	if err != nil {
		return response.Fail(c, apperrors.ErrInternal)
	}
	maps, err := pgx.CollectRows(rows, pgx.RowToMap)
	if err != nil {
		return response.Fail(c, apperrors.ErrInternal)
	}
	if len(maps) == 0 {
		return response.Fail(c, apperrors.ErrNotFound)
	}

	row := maskRow(normalizeRow(maps[0]), sensitive)
	extractLabels(row, fkLabels)
	h.auditLog(c, claimsFrom(c).Email, "DATA_VIEW_ROW", appCode, map[string]interface{}{"table": table, "pk_column": pkCol, "pk_value": id})
	return response.Success(c, "Chi tiết bản ghi.", fiber.Map{"pk_column": pkCol, "row": row})
}

type updateDataRowRequest struct {
	Column string `json:"column"`
	Value  string `json:"value"`
}

// UpdateDataRow — sửa đúng 1 cột của 1 dòng (can thiệp dữ liệu vi phạm). Cấm sửa cột khoá
// chính và cột nhạy cảm (zero-knowledge) — chỉ Super Admin/App Manager (xem routes.go).
func (h *Handlers) UpdateDataRow(c *fiber.Ctx) error {
	appCode := c.Params("app_code")
	table := c.Params("table")
	id := c.Params("id")
	schema, pkCol, cols, sensitive, aerr := h.resolveTable(c, appCode, table)
	if aerr != nil {
		return response.Fail(c, aerr)
	}
	if pkCol == "" {
		return response.Fail(c, apperrors.New(422, "DATA_NO_PK", "Bảng này không có đúng 1 cột khoá chính, không hỗ trợ sửa theo dòng."))
	}

	var req updateDataRowRequest
	if err := c.BodyParser(&req); err != nil {
		return response.Fail(c, apperrors.ErrInvalidJSON)
	}
	if req.Column == "" {
		return response.Fail(c, apperrors.ErrInvalidParameters, response.FieldError{Field: "column", Reason: "Bắt buộc."})
	}

	validCol := false
	for _, col := range cols {
		if col.Name == req.Column {
			validCol = true
			break
		}
	}
	if !validCol {
		return response.Fail(c, apperrors.ErrInvalidParameters, response.FieldError{Field: "column", Reason: "Cột không tồn tại trong bảng này."})
	}
	if req.Column == pkCol {
		return response.Fail(c, apperrors.ErrForbidden)
	}
	if sensitive[req.Column] {
		return response.Fail(c, apperrors.New(403, "DATA_SENSITIVE_COLUMN", "Cột này chứa dữ liệu mã hoá đầu-cuối, không thể sửa qua Admin Dashboard."))
	}

	ident := pgx.Identifier{schema, table}.Sanitize()
	pkIdent := pgx.Identifier{pkCol}.Sanitize()
	colIdent := pgx.Identifier{req.Column}.Sanitize()
	tag, err := h.DB.Pool.Exec(c.Context(), "UPDATE "+ident+" SET "+colIdent+" = $1 WHERE "+pkIdent+" = $2", req.Value, id)
	if err != nil {
		return response.Fail(c, apperrors.ErrInternal)
	}
	if tag.RowsAffected() == 0 {
		return response.Fail(c, apperrors.ErrNotFound)
	}

	h.auditLog(c, claimsFrom(c).Email, "DATA_UPDATE_ROW", appCode, map[string]interface{}{
		"table": table, "pk_column": pkCol, "pk_value": id, "column": req.Column,
	})
	return response.Success(c, "Đã cập nhật bản ghi.", nil)
}

// DeleteDataRow — xoá hẳn 1 dòng (can thiệp dữ liệu vi phạm). Cho phép cả trên bảng có cột
// nhạy cảm (zero-knowledge) — không cần đọc được nội dung mới xoá được.
func (h *Handlers) DeleteDataRow(c *fiber.Ctx) error {
	appCode := c.Params("app_code")
	table := c.Params("table")
	id := c.Params("id")
	schema, pkCol, _, _, aerr := h.resolveTable(c, appCode, table)
	if aerr != nil {
		return response.Fail(c, aerr)
	}
	if pkCol == "" {
		return response.Fail(c, apperrors.New(422, "DATA_NO_PK", "Bảng này không có đúng 1 cột khoá chính, không hỗ trợ xoá theo dòng."))
	}

	ident := pgx.Identifier{schema, table}.Sanitize()
	pkIdent := pgx.Identifier{pkCol}.Sanitize()
	tag, err := h.DB.Pool.Exec(c.Context(), "DELETE FROM "+ident+" WHERE "+pkIdent+" = $1", id)
	if err != nil {
		return response.Fail(c, apperrors.ErrInternal)
	}
	if tag.RowsAffected() == 0 {
		return response.Fail(c, apperrors.ErrNotFound)
	}

	h.auditLog(c, claimsFrom(c).Email, "DATA_DELETE_ROW", appCode, map[string]interface{}{"table": table, "pk_column": pkCol, "pk_value": id})
	return response.Success(c, "Đã xoá bản ghi.", nil)
}

type lockUserRequest struct {
	Reason string `json:"reason"`
}

// LockUser — khoá tài khoản user của 1 app do vi phạm chính sách. Gateway (Dispatch) sẽ
// chặn MỌI request yêu cầu require_user_jwt=true của user này ngay từ request kế tiếp.
func (h *Handlers) LockUser(c *fiber.Ctx) error {
	appCode := c.Params("app_code")
	userID := c.Params("user_id")
	if _, err := h.appIDByCode(c, appCode); err != nil {
		return response.Fail(c, apperrors.ErrNotFound)
	}

	var req lockUserRequest
	if err := c.BodyParser(&req); err != nil {
		return response.Fail(c, apperrors.ErrInvalidJSON)
	}
	if req.Reason == "" {
		return response.Fail(c, apperrors.ErrInvalidParameters, response.FieldError{Field: "reason", Reason: "Bắt buộc ghi rõ lý do khoá."})
	}

	claims := claimsFrom(c)
	var tag interface{ RowsAffected() int64 }
	err := h.DB.WithAppSchema(c.Context(), database.SchemaName(appCode), func(tx pgx.Tx) error {
		t, err := tx.Exec(c.Context(), `UPDATE users SET locked_at = NOW(), locked_reason = $1, locked_by = $2 WHERE id = $3`,
			req.Reason, claims.Email, userID)
		tag = t
		return err
	})
	if err != nil {
		return response.Fail(c, apperrors.ErrInternal)
	}
	if tag.RowsAffected() == 0 {
		return response.Fail(c, apperrors.ErrNotFound)
	}

	h.auditLog(c, claims.Email, "DATA_LOCK_USER", appCode, map[string]interface{}{"user_id": userID, "reason": req.Reason})
	return response.Success(c, "Đã khoá tài khoản user.", nil)
}

// UnlockUser — mở khoá lại tài khoản user.
func (h *Handlers) UnlockUser(c *fiber.Ctx) error {
	appCode := c.Params("app_code")
	userID := c.Params("user_id")
	if _, err := h.appIDByCode(c, appCode); err != nil {
		return response.Fail(c, apperrors.ErrNotFound)
	}

	claims := claimsFrom(c)
	var tag interface{ RowsAffected() int64 }
	err := h.DB.WithAppSchema(c.Context(), database.SchemaName(appCode), func(tx pgx.Tx) error {
		t, err := tx.Exec(c.Context(), `UPDATE users SET locked_at = NULL, locked_reason = NULL, locked_by = NULL WHERE id = $1`, userID)
		tag = t
		return err
	})
	if err != nil {
		return response.Fail(c, apperrors.ErrInternal)
	}
	if tag.RowsAffected() == 0 {
		return response.Fail(c, apperrors.ErrNotFound)
	}

	h.auditLog(c, claims.Email, "DATA_UNLOCK_USER", appCode, map[string]interface{}{"user_id": userID})
	return response.Success(c, "Đã mở khoá tài khoản user.", nil)
}
