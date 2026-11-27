package admin

import (
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/pquerna/otp/totp"
	"golang.org/x/crypto/bcrypt"

	"dev1002-api-center/core-api/internal/cryptoutil"
	apperrors "dev1002-api-center/core-api/internal/errors"
	"dev1002-api-center/core-api/internal/response"
)

// GetSecurity — SCR-05: Hiển thị X-App-ID công khai + Primary App Secret bị che (masked).
func (h *Handlers) GetSecurity(c *fiber.Ctx) error {
	appCode := c.Params("app_code")
	var appID, status string
	var rateLimit int
	var secondaryExpires *time.Time
	row := h.DB.Pool.QueryRow(c.Context(), `
		SELECT app_id, status, rate_limit_rpm, secondary_secret_expires_at
		FROM core.apps WHERE app_code = $1`, appCode)
	if err := row.Scan(&appID, &status, &rateLimit, &secondaryExpires); err != nil {
		return response.Fail(c, apperrors.ErrNotFound)
	}

	return response.Success(c, "Thông tin bảo mật ứng dụng.", fiber.Map{
		"app_id":                      appID,
		"app_secret_masked":           "••••••••••••",
		"status":                      status,
		"rate_limit_rpm":              rateLimit,
		"secondary_secret_active":     secondaryExpires != nil && secondaryExpires.After(time.Now()),
		"secondary_secret_expires_at": secondaryExpires,
	})
}

type revealSecretRequest struct {
	Password string `json:"password"`
	OTP      string `json:"otp"`
}

// RevealSecret — SCR-05: Hiển thị rõ Primary App Secret trong 60 giây, YÊU CẦU xác thực
// lại mật khẩu/OTP của chính Admin đang thao tác (không dùng lại OTP của lúc login).
func (h *Handlers) RevealSecret(c *fiber.Ctx) error {
	claims := claimsFrom(c)
	var req revealSecretRequest
	if err := c.BodyParser(&req); err != nil {
		return response.Fail(c, apperrors.ErrInvalidJSON)
	}

	var passwordHash, totpSecret string
	var totpEnabled bool
	if err := h.DB.Pool.QueryRow(c.Context(), `SELECT password_hash, COALESCE(totp_secret,''), totp_enabled FROM core.admin_users WHERE id = $1`, claims.UserID).
		Scan(&passwordHash, &totpSecret, &totpEnabled); err != nil {
		return response.Fail(c, apperrors.ErrInternal)
	}
	if bcrypt.CompareHashAndPassword([]byte(passwordHash), []byte(req.Password)) != nil {
		return response.Fail(c, apperrors.ErrInvalidLogin)
	}
	if totpEnabled && (req.OTP == "" || !totp.Validate(req.OTP, totpSecret)) {
		return response.Fail(c, apperrors.ErrInvalidLogin)
	}

	appCode := c.Params("app_code")
	var encSecret string
	if err := h.DB.Pool.QueryRow(c.Context(), `SELECT app_secret FROM core.apps WHERE app_code = $1`, appCode).Scan(&encSecret); err != nil {
		return response.Fail(c, apperrors.ErrNotFound)
	}
	plain, err := h.Enc.Decrypt(encSecret)
	if err != nil {
		return response.Fail(c, apperrors.ErrInternal)
	}

	h.auditLog(c, claims.Email, "REVEAL_SECRET", appCode, nil)
	return response.Success(c, "App Secret sẽ chỉ hiển thị trong 60 giây.", fiber.Map{
		"app_secret":      plain,
		"visible_for_sec": 60,
	})
}

type rotateSecretRequest struct {
	GraceDays int `json:"grace_days"` // 7 | 14 | 30
}

// RotateSecret — SCR-05: Xoay vòng Khóa Không Gián đoạn (Hình 3). Khóa hiện tại chuyển
// xuống secondary_secret với TTL Grace Period, đồng thời sinh primary_secret mới ngay lập tức.
func (h *Handlers) RotateSecret(c *fiber.Ctx) error {
	appCode := c.Params("app_code")
	var req rotateSecretRequest
	_ = c.BodyParser(&req)
	if req.GraceDays != 7 && req.GraceDays != 14 && req.GraceDays != 30 {
		req.GraceDays = 14
	}

	var appID, currentEncSecret string
	if err := h.DB.Pool.QueryRow(c.Context(), `SELECT app_id, app_secret FROM core.apps WHERE app_code = $1`, appCode).
		Scan(&appID, &currentEncSecret); err != nil {
		return response.Fail(c, apperrors.ErrNotFound)
	}

	newSecret, err := cryptoutil.GenerateAppSecret()
	if err != nil {
		return response.Fail(c, apperrors.ErrInternal)
	}
	newEncSecret, err := h.Enc.Encrypt(newSecret)
	if err != nil {
		return response.Fail(c, apperrors.ErrInternal)
	}
	expiresAt := time.Now().Add(time.Duration(req.GraceDays) * 24 * time.Hour)

	_, err = h.DB.Pool.Exec(c.Context(), `
		UPDATE core.apps SET
			secondary_secret = $1, secondary_secret_expires_at = $2,
			app_secret = $3, updated_at = NOW()
		WHERE app_code = $4`,
		currentEncSecret, expiresAt, newEncSecret, appCode)
	if err != nil {
		return response.Fail(c, apperrors.ErrInternal)
	}

	if err := h.Store.Refresh(c.Context(), appID); err != nil {
		// cache sẽ tự nạp lại ở request kế tiếp nếu refresh lỗi tạm thời
	}

	h.auditLog(c, claimsFrom(c).Email, "ROTATE_SECRET", appCode, map[string]interface{}{
		"grace_days": req.GraceDays, "secondary_expires_at": expiresAt,
	})

	return response.Success(c, "Xoay vòng App Secret thành công — phiên bản cũ vẫn hoạt động trong thời gian chuyển tiếp.", fiber.Map{
		"app_secret":           newSecret, // hiển thị 1 lần duy nhất
		"secondary_expires_at": expiresAt,
		"grace_days":           req.GraceDays,
	})
}

type updateStatusRequest struct {
	Status       string `json:"status"` // ACTIVE | MAINTENANCE | SUSPENDED
	RateLimitRPM int    `json:"rate_limit_rpm"`
}

// UpdateStatus — SCR-05: Cấu hình Giới hạn & Trạng thái (rate_limit_rpm, ACTIVE/MAINTENANCE/SUSPENDED).
func (h *Handlers) UpdateStatus(c *fiber.Ctx) error {
	appCode := c.Params("app_code")
	var req updateStatusRequest
	if err := c.BodyParser(&req); err != nil {
		return response.Fail(c, apperrors.ErrInvalidJSON)
	}
	if req.Status != "ACTIVE" && req.Status != "MAINTENANCE" && req.Status != "SUSPENDED" {
		return response.Fail(c, apperrors.ErrInvalidParameters, response.FieldError{Field: "status", Reason: "Phải là ACTIVE, MAINTENANCE hoặc SUSPENDED."})
	}
	if req.RateLimitRPM <= 0 {
		return response.Fail(c, apperrors.ErrInvalidParameters, response.FieldError{Field: "rate_limit_rpm", Reason: "Phải lớn hơn 0."})
	}

	var appID string
	tag, err := h.DB.Pool.Exec(c.Context(), `UPDATE core.apps SET status=$1, rate_limit_rpm=$2, updated_at=NOW() WHERE app_code=$3`, req.Status, req.RateLimitRPM, appCode)
	if err != nil {
		return response.Fail(c, apperrors.ErrInternal)
	}
	if tag.RowsAffected() == 0 {
		return response.Fail(c, apperrors.ErrNotFound)
	}
	_ = h.DB.Pool.QueryRow(c.Context(), `SELECT app_id FROM core.apps WHERE app_code=$1`, appCode).Scan(&appID)
	h.Store.Invalidate(c.Context(), appID)

	h.auditLog(c, claimsFrom(c).Email, "UPDATE_APP_STATUS", appCode, map[string]interface{}{
		"status": req.Status, "rate_limit_rpm": req.RateLimitRPM,
	})
	return response.Success(c, "Cập nhật cấu hình bảo mật thành công.", req)
}
