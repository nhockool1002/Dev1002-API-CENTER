package admin

import (
	"errors"

	"github.com/gofiber/fiber/v2"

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
	return response.Success(c, "Danh sách file.", fiber.Map{
		"prefix": storage.AppFolderPrefix(appCode),
		"files":  files,
	})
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
