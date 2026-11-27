package admin

import (
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/jackc/pgx/v5"
	"github.com/pquerna/otp/totp"
	"golang.org/x/crypto/bcrypt"

	apperrors "dev1002-api-center/core-api/internal/errors"
	"dev1002-api-center/core-api/internal/response"
)

type loginRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
	OTP      string `json:"otp"`
}

const (
	maxLoginAttempts = 5
	lockDuration     = 15 * time.Minute
)

// Login — SCR-01: Email + Mật khẩu + mã OTP 6 số (Google Authenticator).
// Sau 5 lần nhập sai liên tiếp, khóa tạm thời IP trong 15 phút (ghi core.audit_logs).
func (h *Handlers) Login(c *fiber.Ctx) error {
	ip := c.IP()
	lockKey := "login_lock:" + ip
	failKey := "login_fail:" + ip

	if locked, _ := h.Redis.Exists(c.Context(), lockKey).Result(); locked > 0 {
		return response.Fail(c, apperrors.ErrIPLocked)
	}

	var req loginRequest
	if err := c.BodyParser(&req); err != nil {
		return response.Fail(c, apperrors.ErrInvalidJSON)
	}

	ok, user := h.verifyCredentials(c, req)
	if !ok {
		count, _ := h.Redis.Incr(c.Context(), failKey).Result()
		h.Redis.Expire(c.Context(), failKey, lockDuration)
		h.auditLog(c, req.Email, "LOGIN_FAILED", "", map[string]interface{}{"ip": ip, "attempt": count})
		if count >= maxLoginAttempts {
			h.Redis.Set(c.Context(), lockKey, 1, lockDuration)
			h.auditLog(c, req.Email, "LOGIN_IP_LOCKED", "", map[string]interface{}{"ip": ip})
		}
		return response.Fail(c, apperrors.ErrInvalidLogin)
	}

	h.Redis.Del(c.Context(), failKey, lockKey)

	assignedApps, err := h.loadAssignedAppCodes(c, user.id)
	if err != nil {
		return response.Fail(c, apperrors.ErrInternal)
	}

	token, err := h.Issuer.Issue(user.id, user.email, user.fullName, user.role, assignedApps)
	if err != nil {
		return response.Fail(c, apperrors.ErrInternal)
	}

	h.auditLog(c, user.email, "LOGIN", "", map[string]interface{}{"ip": ip})

	return response.Success(c, "Đăng nhập thành công.", fiber.Map{
		"access_token": token,
		"token_type":   "Bearer",
		"expires_in":   int((8 * time.Hour).Seconds()),
		"user": fiber.Map{
			"email":         user.email,
			"full_name":     user.fullName,
			"role":          user.role,
			"assigned_apps": assignedApps,
		},
	})
}

type adminUser struct {
	id           string
	email        string
	fullName     string
	passwordHash string
	role         string
	totpSecret   string
	totpEnabled  bool
	isActive     bool
}

func (h *Handlers) verifyCredentials(c *fiber.Ctx, req loginRequest) (bool, *adminUser) {
	row := h.DB.Pool.QueryRow(c.Context(), `
		SELECT id, email, full_name, password_hash, role, COALESCE(totp_secret,''), totp_enabled, is_active
		FROM core.admin_users WHERE email = $1`, req.Email)

	var u adminUser
	if err := row.Scan(&u.id, &u.email, &u.fullName, &u.passwordHash, &u.role, &u.totpSecret, &u.totpEnabled, &u.isActive); err != nil {
		if err != pgx.ErrNoRows {
			return false, nil
		}
		return false, nil
	}
	if !u.isActive {
		return false, nil
	}
	if bcrypt.CompareHashAndPassword([]byte(u.passwordHash), []byte(req.Password)) != nil {
		return false, nil
	}
	if u.totpEnabled {
		if req.OTP == "" || !totp.Validate(req.OTP, u.totpSecret) {
			return false, nil
		}
	}
	return true, &u
}

func (h *Handlers) loadAssignedAppCodes(c *fiber.Ctx, adminUserID string) ([]string, error) {
	rows, err := h.DB.Pool.Query(c.Context(), `
		SELECT a.app_code FROM core.admin_user_apps au
		JOIN core.apps a ON a.id = au.app_id
		WHERE au.admin_user_id = $1`, adminUserID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var codes []string
	for rows.Next() {
		var code string
		if err := rows.Scan(&code); err != nil {
			return nil, err
		}
		codes = append(codes, code)
	}
	return codes, rows.Err()
}

func (h *Handlers) auditLog(c *fiber.Ctx, adminEmail, action, targetAppCode string, payload map[string]interface{}) {
	_, _ = h.DB.Pool.Exec(c.Context(), `
		INSERT INTO core.audit_logs (admin_email, action, target_app_code, payload)
		VALUES ($1,$2,NULLIF($3,''),$4::jsonb)`, adminEmail, action, targetAppCode, toJSONB(payload))
}
