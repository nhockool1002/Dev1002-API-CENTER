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

type columnMeta struct {
	Name      string `json:"name"`
	DataType  string `json:"data_type"`
	Sensitive bool   `json:"sensitive"`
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

	ident := pgx.Identifier{schema, table}.Sanitize()
	var args []interface{}
	where := ""
	if q != "" {
		var ors []string
		for _, col := range cols {
			colIdent := pgx.Identifier{col.Name}.Sanitize()
			ors = append(ors, colIdent+"::text ILIKE $1")
		}
		if len(ors) > 0 {
			args = append(args, "%"+q+"%")
			where = " WHERE " + strings.Join(ors, " OR ")
		}
	}

	var total int64
	if err := h.DB.Pool.QueryRow(c.Context(), "SELECT COUNT(*) FROM "+ident+where, args...).Scan(&total); err != nil {
		return response.Fail(c, apperrors.ErrInternal)
	}

	orderBy := ""
	if pkCol != "" {
		orderBy = " ORDER BY " + pgx.Identifier{pkCol}.Sanitize() + " DESC"
	}
	args = append(args, limit, (page-1)*limit)
	query := "SELECT * FROM " + ident + where + orderBy + " LIMIT $" + strconv.Itoa(len(args)-1) + " OFFSET $" + strconv.Itoa(len(args))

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

	ident := pgx.Identifier{schema, table}.Sanitize()
	pkIdent := pgx.Identifier{pkCol}.Sanitize()
	rows, err := h.DB.Pool.Query(c.Context(), "SELECT * FROM "+ident+" WHERE "+pkIdent+" = $1", id)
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

	h.auditLog(c, claimsFrom(c).Email, "DATA_VIEW_ROW", appCode, map[string]interface{}{"table": table, "pk_column": pkCol, "pk_value": id})
	return response.Success(c, "Chi tiết bản ghi.", fiber.Map{"pk_column": pkCol, "row": maskRow(normalizeRow(maps[0]), sensitive)})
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
