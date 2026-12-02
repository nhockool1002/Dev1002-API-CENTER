package admin

import (
	"errors"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/gofiber/fiber/v2"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"dev1002-api-center/core-api/internal/cryptoutil"
	"dev1002-api-center/core-api/internal/database"
	apperrors "dev1002-api-center/core-api/internal/errors"
	"dev1002-api-center/core-api/internal/response"
	"dev1002-api-center/core-api/internal/storage"
)

var appCodeRegex = regexp.MustCompile(`^[a-z][a-z0-9_]{1,29}$`)

type appSummary struct {
	AppCode     string `json:"app_code"`
	AppName     string `json:"app_name"`
	SchemaName  string `json:"schema_name"`
	Android     string `json:"android_package"`
	IOS         string `json:"ios_bundle_id"`
	Status      string `json:"status"`
	EndpointCnt int    `json:"endpoint_count"`
}

// ListApps — SCR-03: Danh sách ứng dụng (Workspaces). App Manager/Developer chỉ thấy
// các app đã được gán; Super Admin thấy toàn bộ.
func (h *Handlers) ListApps(c *fiber.Ctx) error {
	claims := claimsFrom(c)

	query := `
		SELECT a.app_code, a.app_name, a.schema_name, COALESCE(a.android_package,''), COALESCE(a.ios_bundle_id,''),
		       a.status, (SELECT COUNT(*) FROM core.app_endpoints e WHERE e.app_id = a.id)
		FROM core.apps a`
	var rows pgx.Rows
	var err error
	if claims.IsSuperAdmin() {
		query += " ORDER BY a.created_at DESC"
		rows, err = h.DB.Pool.Query(c.Context(), query)
	} else {
		query += " WHERE a.app_code = ANY($1) ORDER BY a.created_at DESC"
		rows, err = h.DB.Pool.Query(c.Context(), query, claims.AssignedApps)
	}
	if err != nil {
		return response.Fail(c, apperrors.ErrInternal)
	}
	defer rows.Close()

	apps := []appSummary{}
	for rows.Next() {
		var a appSummary
		if err := rows.Scan(&a.AppCode, &a.AppName, &a.SchemaName, &a.Android, &a.IOS, &a.Status, &a.EndpointCnt); err != nil {
			return response.Fail(c, apperrors.ErrInternal)
		}
		apps = append(apps, a)
	}
	return response.Success(c, "Danh sách ứng dụng.", apps)
}

type createAppRequest struct {
	AppName        string `json:"app_name"`
	AppCode        string `json:"app_code"`
	AndroidPackage string `json:"android_package"`
	IOSBundleID    string `json:"ios_bundle_id"`
}

// CreateApp — SCR-03: Khởi tạo Workspace mới + PostgreSQL Schema độc lập (Hình 1).
// Chỉ Super Admin được phép (xem Ma trận RBAC mục 5).
func (h *Handlers) CreateApp(c *fiber.Ctx) error {
	var req createAppRequest
	if err := c.BodyParser(&req); err != nil {
		return response.Fail(c, apperrors.ErrInvalidJSON)
	}

	var fieldErrs []response.FieldError
	if req.AppName == "" {
		fieldErrs = append(fieldErrs, response.FieldError{Field: "app_name", Reason: "Tên ứng dụng là bắt buộc."})
	}
	if !appCodeRegex.MatchString(req.AppCode) {
		fieldErrs = append(fieldErrs, response.FieldError{Field: "app_code", Reason: "app_code phải là chữ thường, số, gạch dưới, 2-30 ký tự, bắt đầu bằng chữ cái."})
	}
	if len(fieldErrs) > 0 {
		return response.Fail(c, apperrors.ErrInvalidParameters, fieldErrs...)
	}

	schemaName := database.SchemaName(req.AppCode)

	appID, err := cryptoutil.GenerateAppID(req.AppCode)
	if err != nil {
		return response.Fail(c, apperrors.ErrInternal)
	}
	appSecret, err := cryptoutil.GenerateAppSecret()
	if err != nil {
		return response.Fail(c, apperrors.ErrInternal)
	}
	encSecret, err := h.Enc.Encrypt(appSecret)
	if err != nil {
		return response.Fail(c, apperrors.ErrInternal)
	}

	var newAppUUID string
	txErr := h.DB.WithTx(c.Context(), func(tx pgx.Tx) error {
		row := tx.QueryRow(c.Context(), `
			INSERT INTO core.apps (app_code, app_name, schema_name, app_id, app_secret, android_package, ios_bundle_id)
			VALUES ($1,$2,$3,$4,$5,NULLIF($6,''),NULLIF($7,''))
			RETURNING id`,
			req.AppCode, req.AppName, schemaName, appID, encSecret, req.AndroidPackage, req.IOSBundleID)
		if err := row.Scan(&newAppUUID); err != nil {
			if isUniqueViolation(err) {
				return apperrors.ErrAlreadyExists
			}
			return err
		}

		if _, err := tx.Exec(c.Context(), "CREATE SCHEMA IF NOT EXISTS "+pgIdent(schemaName)); err != nil {
			return err
		}
		if _, err := tx.Exec(c.Context(), `SELECT set_config('search_path', $1, true)`, schemaName+",public"); err != nil {
			return err
		}
		templateDir := filepath.Join("migrations", "app_template")
		return h.DB.RunAppTemplateMigrations(c.Context(), tx, templateDir)
	})
	if txErr != nil {
		if appErr, ok := txErr.(*apperrors.AppError); ok {
			return response.Fail(c, appErr)
		}
		return response.Fail(c, apperrors.ErrInternal)
	}

	if err := h.Store.Refresh(c.Context(), appID); err != nil {
		// Không chặn việc tạo app; cache sẽ tự nạp lại ở request kế tiếp.
	}

	// Tạo sẵn folder riêng của app trong bucket R2 dùng chung (best-effort — bỏ qua
	// nếu hệ thống chưa cấu hình lưu trữ, không chặn việc tạo app).
	if storageSet, err := h.Storage.Load(c.Context()); err == nil {
		_ = storage.EnsureAppFolder(c.Context(), storageSet, req.AppCode)
	}

	h.auditLog(c, claimsFrom(c).Email, "CREATE_APP", req.AppCode, map[string]interface{}{
		"app_name": req.AppName, "schema_name": schemaName,
	})

	return response.Created(c, "Khởi tạo Workspace & Schema thành công.", fiber.Map{
		"app_code":    req.AppCode,
		"schema_name": schemaName,
		"app_id":      appID,
		"app_secret":  appSecret, // CHỈ hiển thị 1 lần duy nhất tại thời điểm tạo
		"warning":     "Hãy lưu lại App Secret ngay — hệ thống sẽ không hiển thị lại dạng plaintext này.",
	})
}

// GetApp trả về thông tin cơ bản một app theo app_code (dùng cho trang chi tiết Workspace).
func (h *Handlers) GetApp(c *fiber.Ctx) error {
	appCode := c.Params("app_code")
	row := h.DB.Pool.QueryRow(c.Context(), `
		SELECT app_code, app_name, schema_name, COALESCE(android_package,''), COALESCE(ios_bundle_id,''), status,
		       rate_limit_rpm
		FROM core.apps WHERE app_code = $1`, appCode)

	var a struct {
		AppCode      string `json:"app_code"`
		AppName      string `json:"app_name"`
		SchemaName   string `json:"schema_name"`
		Android      string `json:"android_package"`
		IOS          string `json:"ios_bundle_id"`
		Status       string `json:"status"`
		RateLimitRPM int    `json:"rate_limit_rpm"`
	}
	if err := row.Scan(&a.AppCode, &a.AppName, &a.SchemaName, &a.Android, &a.IOS, &a.Status, &a.RateLimitRPM); err != nil {
		if err == pgx.ErrNoRows {
			return response.Fail(c, apperrors.ErrNotFound)
		}
		return response.Fail(c, apperrors.ErrInternal)
	}
	return response.Success(c, "Chi tiết ứng dụng.", a)
}

type updateAppRequest struct {
	AppName string `json:"app_name"`
}

// UpdateApp — sửa tên hiển thị (app_name) của ứng dụng. app_code/schema_name là định danh
// kỹ thuật gắn với Schema DB & cặp khoá ký số, không cho đổi sau khi tạo.
func (h *Handlers) UpdateApp(c *fiber.Ctx) error {
	appCode := c.Params("app_code")
	var req updateAppRequest
	if err := c.BodyParser(&req); err != nil {
		return response.Fail(c, apperrors.ErrInvalidJSON)
	}
	req.AppName = strings.TrimSpace(req.AppName)
	if req.AppName == "" {
		return response.Fail(c, apperrors.ErrInvalidParameters, response.FieldError{Field: "app_name", Reason: "Tên ứng dụng là bắt buộc."})
	}

	tag, err := h.DB.Pool.Exec(c.Context(), `UPDATE core.apps SET app_name=$1, updated_at=NOW() WHERE app_code=$2`, req.AppName, appCode)
	if err != nil {
		return response.Fail(c, apperrors.ErrInternal)
	}
	if tag.RowsAffected() == 0 {
		return response.Fail(c, apperrors.ErrNotFound)
	}

	h.auditLog(c, claimsFrom(c).Email, "UPDATE_APP_NAME", appCode, map[string]interface{}{"app_name": req.AppName})
	return response.Success(c, "Đã cập nhật tên ứng dụng.", fiber.Map{"app_code": appCode, "app_name": req.AppName})
}

func isUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		return pgErr.Code == "23505"
	}
	return false
}

func pgIdent(name string) string {
	// app_code đã được validate bằng regex ^[a-z][a-z0-9_]{1,29}$ nên an toàn để nối trực tiếp,
	// nhưng vẫn bọc double-quote theo chuẩn SQL identifier để phòng thủ nhiều lớp.
	return `"` + name + `"`
}
