package admin

import (
	"errors"
	"path"
	"strings"

	"github.com/gofiber/fiber/v2"

	"dev1002-api-center/core-api/internal/database"
	apperrors "dev1002-api-center/core-api/internal/errors"
	"dev1002-api-center/core-api/internal/response"
	"dev1002-api-center/core-api/internal/storage"
)

// GetStorageSettings — Màn hình Cấu hình Lưu trữ: hiển thị cấu hình R2 hiện tại (ẩn secret).
func (h *Handlers) GetStorageSettings(c *fiber.Ctx) error {
	set, err := h.Storage.Load(c.Context())
	if err != nil {
		if errors.Is(err, storage.ErrNotConfigured) {
			return response.Success(c, "Chưa cấu hình lưu trữ.", fiber.Map{"configured": false})
		}
		return response.Fail(c, apperrors.ErrInternal)
	}
	masked := set.Masked()
	masked["configured"] = true
	return response.Success(c, "Cấu hình lưu trữ hiện tại.", masked)
}

type storageSettingsRequest struct {
	AccountID       string `json:"account_id"`
	AccessKeyID     string `json:"access_key_id"`
	SecretAccessKey string `json:"secret_access_key"`
	Bucket          string `json:"bucket"`
	PublicBaseURL   string `json:"public_base_url"`
}

func (req storageSettingsRequest) validate(requireSecret bool) []response.FieldError {
	var errs []response.FieldError
	if req.AccountID == "" {
		errs = append(errs, response.FieldError{Field: "account_id", Reason: "Cloudflare Account ID là bắt buộc."})
	}
	if req.AccessKeyID == "" {
		errs = append(errs, response.FieldError{Field: "access_key_id", Reason: "Access Key ID là bắt buộc."})
	}
	if req.Bucket == "" {
		errs = append(errs, response.FieldError{Field: "bucket", Reason: "Tên Bucket là bắt buộc."})
	}
	if requireSecret && req.SecretAccessKey == "" {
		errs = append(errs, response.FieldError{Field: "secret_access_key", Reason: "Secret Access Key là bắt buộc cho lần cấu hình đầu tiên."})
	}
	return errs
}

// UpdateStorageSettings — Lưu cấu hình kết nối R2 (chỉ Super Admin). Để trống
// secret_access_key khi chỉnh sửa để giữ nguyên khóa đã lưu trước đó.
func (h *Handlers) UpdateStorageSettings(c *fiber.Ctx) error {
	var req storageSettingsRequest
	if err := c.BodyParser(&req); err != nil {
		return response.Fail(c, apperrors.ErrInvalidJSON)
	}

	_, loadErr := h.Storage.Load(c.Context())
	firstTime := errors.Is(loadErr, storage.ErrNotConfigured)
	if fieldErrs := req.validate(firstTime); len(fieldErrs) > 0 {
		return response.Fail(c, apperrors.ErrInvalidParameters, fieldErrs...)
	}

	err := h.Storage.Save(c.Context(), storageSettingsAdapt(req, claimsFrom(c).Email))
	if err != nil {
		if errors.Is(err, storage.ErrNotConfigured) {
			return response.Fail(c, apperrors.ErrInvalidParameters,
				response.FieldError{Field: "secret_access_key", Reason: "Cần nhập Secret Access Key cho lần cấu hình đầu tiên."})
		}
		return response.Fail(c, apperrors.ErrInternal)
	}

	h.auditLog(c, claimsFrom(c).Email, "UPDATE_STORAGE_SETTINGS", "", fiber.Map{
		"account_id": req.AccountID, "bucket": req.Bucket,
	})
	return response.Success(c, "Lưu cấu hình lưu trữ thành công.", nil)
}

// TestStorageConnection — Kiểm tra kết nối R2 thật (HeadBucket) trước hoặc sau khi lưu.
func (h *Handlers) TestStorageConnection(c *fiber.Ctx) error {
	var req storageSettingsRequest
	if err := c.BodyParser(&req); err != nil {
		return response.Fail(c, apperrors.ErrInvalidJSON)
	}

	set, loadErr := h.Storage.Load(c.Context())
	effective := storage.Settings{}
	if loadErr == nil {
		effective = *set
	}
	if req.AccountID != "" {
		effective.AccountID = req.AccountID
	}
	if req.AccessKeyID != "" {
		effective.AccessKeyID = req.AccessKeyID
	}
	if req.SecretAccessKey != "" {
		effective.SecretAccessKey = req.SecretAccessKey
	}
	if req.Bucket != "" {
		effective.Bucket = req.Bucket
	}
	if effective.AccountID == "" || effective.AccessKeyID == "" || effective.SecretAccessKey == "" || effective.Bucket == "" {
		return response.Fail(c, apperrors.ErrInvalidParameters,
			response.FieldError{Field: "account_id/access_key_id/secret_access_key/bucket", Reason: "Thiếu thông tin để kiểm tra kết nối."})
	}

	if err := storage.TestConnection(c.Context(), &effective); err != nil {
		return response.Fail(c, apperrors.New(422, "STORAGE_CONNECTION_FAILED", err.Error()))
	}
	return response.Success(c, "Kết nối R2 thành công.", nil)
}

// ListAppStorageFiles — liệt kê file trong folder riêng của 1 ứng dụng bên trong bucket dùng chung.
func (h *Handlers) ListAppStorageFiles(c *fiber.Ctx) error {
	appCode := c.Params("app_code")
	set, err := h.Storage.Load(c.Context())
	if err != nil {
		if errors.Is(err, storage.ErrNotConfigured) {
			return response.Fail(c, apperrors.New(422, "STORAGE_NOT_CONFIGURED", "Hệ thống chưa cấu hình kết nối lưu trữ R2."))
		}
		return response.Fail(c, apperrors.ErrInternal)
	}
	files, err := storage.ListAppFiles(c.Context(), set, appCode)
	if err != nil {
		return response.Fail(c, apperrors.New(422, "STORAGE_CONNECTION_FAILED", err.Error()))
	}
	keys := make([]string, len(files))
	for i, f := range files {
		keys[i] = f.Key
	}
	titles := h.resolveFileTitles(c, appCode, keys)
	filesOut := make([]fiber.Map, len(files))
	for i, f := range files {
		filesOut[i] = fiber.Map{
			"key":           f.Key,
			"title":         titles[f.Key],
			"size_bytes":    f.SizeBytes,
			"last_modified": f.LastModified,
		}
	}
	totalBytes, objectCount, err := storage.GetAppStorageUsage(c.Context(), set, appCode)
	if err != nil {
		return response.Fail(c, apperrors.New(422, "STORAGE_CONNECTION_FAILED", err.Error()))
	}
	return response.Success(c, "Danh sách file.", fiber.Map{
		"prefix":                     storage.AppFolderPrefix(appCode),
		"files":                      filesOut,
		"total_size_bytes":           totalBytes,
		"object_count":               objectCount,
		"estimated_monthly_cost_usd": storage.EstimateMonthlyStorageCostUSD(totalBytes),
	})
}

// extContentTypes ánh xạ phần mở rộng file → Content-Type, dùng riêng thay vì dựa vào
// mime.TypeByExtension (phụ thuộc /etc/mime.types của OS, có thể thiếu trên image Docker
// alpine) để Admin Dashboard xem trước (ảnh/PDF/Word) hoạt động nhất quán ở mọi môi trường.
var extContentTypes = map[string]string{
	".png":  "image/png",
	".jpg":  "image/jpeg",
	".jpeg": "image/jpeg",
	".gif":  "image/gif",
	".webp": "image/webp",
	".svg":  "image/svg+xml",
	".bmp":  "image/bmp",
	".pdf":  "application/pdf",
	".doc":  "application/msword",
	".docx": "application/vnd.openxmlformats-officedocument.wordprocessingml.document",
	".xls":  "application/vnd.ms-excel",
	".xlsx": "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
	".ppt":  "application/vnd.ms-powerpoint",
	".pptx": "application/vnd.openxmlformats-officedocument.presentationml.presentation",
	".txt":  "text/plain; charset=utf-8",
	".csv":  "text/csv; charset=utf-8",
	".json": "application/json",
	".zip":  "application/zip",
}

func contentTypeForKey(key string) string {
	if ct, ok := extContentTypes[strings.ToLower(path.Ext(key))]; ok {
		return ct
	}
	return "application/octet-stream"
}

// DownloadAppStorageFile — tải nội dung 1 file trong folder riêng của app_code (R2),
// dùng cho cả xem trước (ảnh/PDF/Word) và tải xuống trên Admin Dashboard. Key phải nằm
// trong đúng folder của app_code để tránh truy cập chéo sang file của ứng dụng khác.
func (h *Handlers) DownloadAppStorageFile(c *fiber.Ctx) error {
	appCode := c.Params("app_code")
	key := c.Query("key")
	prefix := storage.AppFolderPrefix(appCode)
	if key == "" || !strings.HasPrefix(key, prefix) || strings.Contains(key, "..") {
		return response.Fail(c, apperrors.ErrInvalidParameters,
			response.FieldError{Field: "key", Reason: "Key không hợp lệ hoặc không thuộc ứng dụng này."})
	}

	set, err := h.Storage.Load(c.Context())
	if err != nil {
		if errors.Is(err, storage.ErrNotConfigured) {
			return response.Fail(c, apperrors.New(422, "STORAGE_NOT_CONFIGURED", "Hệ thống chưa cấu hình kết nối lưu trữ R2."))
		}
		return response.Fail(c, apperrors.ErrInternal)
	}

	data, _, err := storage.GetObject(c.Context(), set, key)
	if err != nil {
		if errors.Is(err, storage.ErrObjectNotFound) {
			return response.Fail(c, apperrors.ErrNotFound)
		}
		return response.Fail(c, apperrors.New(422, "STORAGE_CONNECTION_FAILED", err.Error()))
	}

	h.auditLog(c, claimsFrom(c).Email, "VIEW_STORAGE_FILE", appCode, fiber.Map{"key": key})

	filename := path.Base(key)
	c.Set(fiber.HeaderContentType, contentTypeForKey(key))
	c.Set(fiber.HeaderContentDisposition, "inline; filename=\""+filename+"\"")
	return c.Send(data)
}

// maxManualUploadBytes giới hạn dung lượng cho 1 lần upload thủ công qua Admin Dashboard
// (khác hẳn maxBackupSizeBytes của app — đây chỉ là thao tác quản trị viên, không phải
// luồng nghiệp vụ của app).
const maxManualUploadBytes = 50 * 1024 * 1024

// UploadAppStorageFile — Admin tải thủ công 1 file lên folder riêng của app_code (R2).
// Key đầy đủ (gồm cả tên file) do client chỉ định qua query ?key=, phải nằm trong đúng
// folder của app_code để tránh ghi đè chéo sang ứng dụng khác.
func (h *Handlers) UploadAppStorageFile(c *fiber.Ctx) error {
	appCode := c.Params("app_code")
	key := c.Query("key")
	prefix := storage.AppFolderPrefix(appCode)
	if key == "" || !strings.HasPrefix(key, prefix) || strings.Contains(key, "..") || strings.HasSuffix(key, "/") {
		return response.Fail(c, apperrors.ErrInvalidParameters,
			response.FieldError{Field: "key", Reason: "Key không hợp lệ hoặc không thuộc ứng dụng này."})
	}

	data := c.Body()
	if len(data) == 0 {
		return response.Fail(c, apperrors.ErrInvalidParameters,
			response.FieldError{Field: "file", Reason: "File rỗng."})
	}
	if len(data) > maxManualUploadBytes {
		return response.Fail(c, apperrors.New(413, "STORAGE_FILE_TOO_LARGE", "File vượt quá giới hạn 50MB cho upload thủ công."))
	}

	set, err := h.Storage.Load(c.Context())
	if err != nil {
		if errors.Is(err, storage.ErrNotConfigured) {
			return response.Fail(c, apperrors.New(422, "STORAGE_NOT_CONFIGURED", "Hệ thống chưa cấu hình kết nối lưu trữ R2."))
		}
		return response.Fail(c, apperrors.ErrInternal)
	}

	if err := storage.PutObject(c.Context(), set, key, data); err != nil {
		return response.Fail(c, apperrors.New(422, "STORAGE_CONNECTION_FAILED", err.Error()))
	}

	h.auditLog(c, claimsFrom(c).Email, "UPLOAD_STORAGE_FILE", appCode, fiber.Map{"key": key, "size_bytes": len(data)})
	return response.Success(c, "Tải file lên thành công.", fiber.Map{"key": key, "size_bytes": len(data)})
}

// DeleteAppStorageFile — Admin xoá vĩnh viễn 1 file trong folder riêng của app_code (R2).
func (h *Handlers) DeleteAppStorageFile(c *fiber.Ctx) error {
	appCode := c.Params("app_code")
	key := c.Query("key")
	prefix := storage.AppFolderPrefix(appCode)
	if key == "" || !strings.HasPrefix(key, prefix) || strings.Contains(key, "..") {
		return response.Fail(c, apperrors.ErrInvalidParameters,
			response.FieldError{Field: "key", Reason: "Key không hợp lệ hoặc không thuộc ứng dụng này."})
	}

	set, err := h.Storage.Load(c.Context())
	if err != nil {
		if errors.Is(err, storage.ErrNotConfigured) {
			return response.Fail(c, apperrors.New(422, "STORAGE_NOT_CONFIGURED", "Hệ thống chưa cấu hình kết nối lưu trữ R2."))
		}
		return response.Fail(c, apperrors.ErrInternal)
	}

	if err := storage.DeleteObject(c.Context(), set, key); err != nil {
		return response.Fail(c, apperrors.New(422, "STORAGE_CONNECTION_FAILED", err.Error()))
	}

	h.auditLog(c, claimsFrom(c).Email, "DELETE_STORAGE_FILE", appCode, fiber.Map{"key": key})
	return response.Success(c, "Xoá file thành công.", nil)
}

// resolveFileTitles tra cứu tiêu đề thật (title) của file R2 theo r2_key, cho những app có
// bảng "documents" với cột r2_key/title (hiện tại: tramtailieu247) — generic/best-effort:
// app nào không có bảng này (VD kapinotes chỉ lưu object_key, không có khái niệm tiêu đề)
// thì trả map rỗng, không coi là lỗi, để danh sách file vẫn hiển thị bình thường (chỉ không
// có tên thật, chỉ có key).
func (h *Handlers) resolveFileTitles(c *fiber.Ctx, appCode string, keys []string) map[string]string {
	titles := map[string]string{}
	if len(keys) == 0 {
		return titles
	}
	schema := database.SchemaName(appCode)

	var hasMapping bool
	err := h.DB.Pool.QueryRow(c.Context(), `
		SELECT EXISTS(SELECT 1 FROM information_schema.columns WHERE table_schema=$1 AND table_name='documents' AND column_name='r2_key')
		   AND EXISTS(SELECT 1 FROM information_schema.columns WHERE table_schema=$1 AND table_name='documents' AND column_name='title')`,
		schema).Scan(&hasMapping)
	if err != nil || !hasMapping {
		return titles
	}

	rows, err := h.DB.Pool.Query(c.Context(),
		"SELECT r2_key, title FROM "+pgIdent(schema)+".documents WHERE r2_key = ANY($1)", keys)
	if err != nil {
		return titles
	}
	defer rows.Close()
	for rows.Next() {
		var key, title string
		if rows.Scan(&key, &title) == nil {
			titles[key] = title
		}
	}
	return titles
}

func storageSettingsAdapt(req storageSettingsRequest, email string) storage.SaveInput {
	return storage.SaveInput{
		AccountID:       req.AccountID,
		AccessKeyID:     req.AccessKeyID,
		SecretAccessKey: req.SecretAccessKey,
		Bucket:          req.Bucket,
		PublicBaseURL:   req.PublicBaseURL,
		UpdatedBy:       email,
	}
}
