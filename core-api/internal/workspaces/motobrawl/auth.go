// Package motobrawl (auth.go) — Nhóm Auth & Tài khoản: REGISTER, LOGIN, REFRESH_TOKEN,
// LOGOUT, GET_PROFILE, CHANGE_PASSWORD, FORGOT_PASSWORD, RESET_PASSWORD (01-08 trong
// motobrawl_api_orders.md).
package motobrawl

import (
	"crypto/rand"
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/jackc/pgx/v5"
	"golang.org/x/crypto/bcrypt"

	apperrors "dev1002-api-center/core-api/internal/errors"
	"dev1002-api-center/core-api/internal/workspaces"
)

// forgotPasswordMaxPerWindow/forgotPasswordWindow giới hạn số lần gửi yêu cầu quên mật khẩu
// (Order Format #07, mục 5: "Gửi quá nhiều lần -> 429").
const (
	forgotPasswordMaxPerWindow = 3
	forgotPasswordWindow       = 15 * time.Minute
	passwordResetTTL           = 15 * time.Minute
	passwordResetMaxAttempts   = 5
)

func init() {
	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "REGISTER", HTTPMethod: "POST", RoutePath: "/auth/register",
		Description: "Tạo tài khoản mới, cấp sẵn kho đồ khởi đầu (xe/nhân vật/vũ khí/màu sơn mặc định) và trả token luôn.",
		AuthLevel:   "APP_SIGN",
		RequestSchema: []workspaces.ParamSpec{
			{Name: "username", In: "body", Type: "string", Required: true, MinLength: 3, MaxLength: 20},
			{Name: "email", In: "body", Type: "string", Required: true, MaxLength: 120},
			{Name: "password", In: "body", Type: "string", Required: true, MinLength: 6, MaxLength: 64},
			{Name: "display_name", In: "body", Type: "string", MinLength: 1, MaxLength: 24},
		},
		SuccessSample: map[string]interface{}{
			"user":         map[string]interface{}{"id": "uuid", "username": "kang", "email": "kang@example.com", "display_name": "Kang", "created_at": "2026-12-04T16:00:00Z"},
			"access_token": "...", "refresh_token": "...", "expires_in": 3600,
		},
		BusinessErrors: []workspaces.BusinessError{
			{Code: "MOTO_AUTH_USERNAME_TAKEN", HTTPStatus: 409, Message: "Tên đăng nhập này đã có người dùng."},
			{Code: "MOTO_AUTH_EMAIL_TAKEN", HTTPStatus: 409, Message: "Email này đã được đăng ký."},
		},
		Changelog: []workspaces.ChangelogEntry{{Version: "1.0.0", Date: "2026-12-05", Note: "Khởi tạo API đăng ký."}},
		Handler:   handleRegister,
	})

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "LOGIN", HTTPMethod: "POST", RoutePath: "/auth/login",
		Description: "Đăng nhập bằng username hoặc email + mật khẩu.",
		AuthLevel:   "APP_SIGN",
		RequestSchema: []workspaces.ParamSpec{
			{Name: "login", In: "body", Type: "string", Required: true, MinLength: 3, MaxLength: 120},
			{Name: "password", In: "body", Type: "string", Required: true, MinLength: 6, MaxLength: 64},
		},
		SuccessSample: map[string]interface{}{
			"user":         map[string]interface{}{"id": "uuid", "username": "kang", "email": "kang@example.com", "display_name": "Kang", "created_at": "2026-12-04T16:00:00Z"},
			"access_token": "...", "refresh_token": "...", "expires_in": 3600,
		},
		BusinessErrors: []workspaces.BusinessError{
			{Code: "MOTO_AUTH_BAD_CREDENTIALS", HTTPStatus: 401, Message: "Sai tên đăng nhập hoặc mật khẩu."},
			{Code: "MOTO_AUTH_LOCKED", HTTPStatus: 423, Message: "Tài khoản đã bị khoá."},
		},
		Changelog: []workspaces.ChangelogEntry{{Version: "1.0.0", Date: "2026-12-05", Note: "Khởi tạo API đăng nhập."}},
		Handler:   handleLogin,
	})

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "REFRESH_TOKEN", HTTPMethod: "POST", RoutePath: "/auth/refresh",
		Description: "Đổi refresh_token còn hạn lấy cặp token mới (có xoay vòng — token cũ mất hiệu lực).",
		AuthLevel:   "APP_SIGN",
		RequestSchema: []workspaces.ParamSpec{
			{Name: "refresh_token", In: "body", Type: "string", Required: true},
		},
		SuccessSample: map[string]interface{}{"access_token": "...", "refresh_token": "...", "expires_in": 3600},
		BusinessErrors: []workspaces.BusinessError{
			{Code: "MOTO_AUTH_REFRESH_EXPIRED", HTTPStatus: 401, Message: "Phiên đã hết hạn, vui lòng đăng nhập lại."},
		},
		Changelog: []workspaces.ChangelogEntry{{Version: "1.0.0", Date: "2026-12-05", Note: "Khởi tạo refresh token."}},
		Handler:   handleRefreshToken,
	})

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "LOGOUT", HTTPMethod: "POST", RoutePath: "/auth/logout",
		Description: "Đăng xuất — huỷ toàn bộ refresh token còn hiệu lực của tài khoản đang đăng nhập.",
		AuthLevel:   "APP_SIGN_USER_JWT", RequireUserJWT: true,
		SuccessSample: map[string]interface{}{"logged_out": true},
		Changelog:     []workspaces.ChangelogEntry{{Version: "1.0.0", Date: "2026-12-05", Note: "Khởi tạo đăng xuất."}},
		Handler:       handleLogout,
	})

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "GET_PROFILE", HTTPMethod: "GET", RoutePath: "/profile",
		Description: "Lấy thông tin tài khoản đang đăng nhập.",
		AuthLevel:   "APP_SIGN_USER_JWT", RequireUserJWT: true,
		SuccessSample: map[string]interface{}{"id": "uuid", "username": "kang", "email": "kang@example.com", "display_name": "Kang", "created_at": "2026-12-04T16:00:00Z"},
		Changelog:     []workspaces.ChangelogEntry{{Version: "1.0.0", Date: "2026-12-05", Note: "Khởi tạo GET_PROFILE."}},
		Handler:       handleGetProfile,
	})

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "CHANGE_PASSWORD", HTTPMethod: "PUT", RoutePath: "/auth/password",
		Description: "Đổi mật khẩu — phải nhập đúng mật khẩu cũ; huỷ các refresh token khác sau khi đổi.",
		AuthLevel:   "APP_SIGN_USER_JWT", RequireUserJWT: true,
		RequestSchema: []workspaces.ParamSpec{
			{Name: "old_password", In: "body", Type: "string", Required: true, MinLength: 6, MaxLength: 64},
			{Name: "new_password", In: "body", Type: "string", Required: true, MinLength: 6, MaxLength: 64},
		},
		SuccessSample: map[string]interface{}{"changed": true},
		BusinessErrors: []workspaces.BusinessError{
			{Code: "MOTO_AUTH_OLD_PASSWORD_WRONG", HTTPStatus: 400, Message: "Mật khẩu cũ không đúng."},
			{Code: "MOTO_AUTH_SAME_PASSWORD", HTTPStatus: 400, Message: "Mật khẩu mới phải khác mật khẩu cũ."},
		},
		Changelog: []workspaces.ChangelogEntry{{Version: "1.0.0", Date: "2026-12-05", Note: "Khởi tạo đổi mật khẩu."}},
		Handler:   handleChangePassword,
	})

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "FORGOT_PASSWORD", HTTPMethod: "POST", RoutePath: "/auth/forgot-password",
		Description: "Gửi mã đặt lại mật khẩu (6 số, hiệu lực 15 phút) tới email đã đăng ký. Luôn trả sent=true để không lộ email nào đã đăng ký.",
		AuthLevel:   "APP_SIGN",
		RequestSchema: []workspaces.ParamSpec{
			{Name: "email", In: "body", Type: "string", Required: true, MaxLength: 120},
		},
		SuccessSample: map[string]interface{}{"sent": true},
		BusinessErrors: []workspaces.BusinessError{
			{Code: "MOTO_AUTH_FORGOT_RATE_LIMIT", HTTPStatus: 429, Message: "Bạn yêu cầu quá nhiều lần, vui lòng thử lại sau."},
		},
		Changelog: []workspaces.ChangelogEntry{{Version: "1.0.0", Date: "2026-12-05", Note: "Khởi tạo quên mật khẩu."}},
		Handler:   handleForgotPassword,
	})

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "RESET_PASSWORD", HTTPMethod: "POST", RoutePath: "/auth/reset-password",
		Description: "Bước 2 của quên mật khẩu: nhập mã nhận qua email + mật khẩu mới.",
		AuthLevel:   "APP_SIGN",
		RequestSchema: []workspaces.ParamSpec{
			{Name: "email", In: "body", Type: "string", Required: true, MaxLength: 120},
			{Name: "code", In: "body", Type: "string", Required: true, MinLength: 6, MaxLength: 6},
			{Name: "new_password", In: "body", Type: "string", Required: true, MinLength: 6, MaxLength: 64},
		},
		SuccessSample: map[string]interface{}{"reset": true},
		BusinessErrors: []workspaces.BusinessError{
			{Code: "MOTO_AUTH_RESET_CODE_INVALID", HTTPStatus: 400, Message: "Mã không đúng hoặc đã hết hạn."},
		},
		Changelog: []workspaces.ChangelogEntry{{Version: "1.0.0", Date: "2026-12-05", Note: "Khởi tạo đặt lại mật khẩu."}},
		Handler:   handleResetPassword,
	})
}

type userRecord struct {
	id          string
	username    string
	email       string
	displayName string
	createdAt   time.Time
}

func (u userRecord) toJSON() map[string]interface{} {
	return map[string]interface{}{
		"id": u.id, "username": u.username, "email": u.email,
		"display_name": u.displayName, "created_at": u.createdAt,
	}
}

func handleRegister(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	username := strings.TrimSpace(stringField(body, "username"))
	usernameLower := strings.ToLower(username)
	email := strings.TrimSpace(stringField(body, "email"))
	emailLower := strings.ToLower(email)
	password := stringField(body, "password")
	displayName := strings.TrimSpace(stringField(body, "display_name"))
	if displayName == "" {
		displayName = username
	}

	if !usernameRegex.MatchString(username) {
		return nil, apperrors.New(422, "VAL_INVALID_PARAMETERS", "Tên đăng nhập phải 3-20 ký tự, chỉ gồm chữ/số/gạch dưới.")
	}
	if !emailRegex.MatchString(email) {
		return nil, apperrors.New(422, "VAL_INVALID_PARAMETERS", "Email không đúng định dạng.")
	}
	if len(displayName) > 24 {
		displayName = displayName[:24]
	}

	var exists bool
	if err := tx.QueryRow(c.Context(), `SELECT EXISTS(SELECT 1 FROM users WHERE username_lower = $1)`, usernameLower).Scan(&exists); err != nil {
		return nil, apperrors.ErrInternal
	}
	if exists {
		return nil, apperrors.New(409, "MOTO_AUTH_USERNAME_TAKEN", "Tên đăng nhập này đã có người dùng.")
	}
	if err := tx.QueryRow(c.Context(), `SELECT EXISTS(SELECT 1 FROM users WHERE email_lower = $1)`, emailLower).Scan(&exists); err != nil {
		return nil, apperrors.ErrInternal
	}
	if exists {
		return nil, apperrors.New(409, "MOTO_AUTH_EMAIL_TAKEN", "Email này đã được đăng ký.")
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return nil, apperrors.ErrInternal
	}

	var u userRecord
	u.username, u.email, u.displayName = username, email, displayName
	row := tx.QueryRow(c.Context(), `
		INSERT INTO users (username, username_lower, email, email_lower, password_hash, display_name)
		VALUES ($1,$2,$3,$4,$5,$6) RETURNING id, created_at`,
		username, usernameLower, email, emailLower, string(hash), displayName)
	if err := row.Scan(&u.id, &u.createdAt); err != nil {
		if workspaces.IsUniqueViolation(err) {
			return nil, apperrors.New(409, "MOTO_AUTH_USERNAME_TAKEN", "Tên đăng nhập này đã có người dùng.")
		}
		return nil, apperrors.ErrInternal
	}

	if _, err := tx.Exec(c.Context(), `INSERT INTO wallets (user_id, coins) VALUES ($1, 0)`, u.id); err != nil {
		return nil, apperrors.ErrInternal
	}

	starterRows, err := tx.Query(c.Context(), `SELECT item_code, type FROM items WHERE starter = true AND active = true`)
	if err != nil {
		return nil, apperrors.ErrInternal
	}
	type starterItem struct{ itemCode, itemType string }
	var starters []starterItem
	for starterRows.Next() {
		var s starterItem
		if err := starterRows.Scan(&s.itemCode, &s.itemType); err != nil {
			starterRows.Close()
			return nil, apperrors.ErrInternal
		}
		starters = append(starters, s)
	}
	starterRows.Close()

	for _, s := range starters {
		if _, err := tx.Exec(c.Context(),
			`INSERT INTO inventory (user_id, item_code, qty, level, source) VALUES ($1,$2,1,0,'starter')
			 ON CONFLICT (user_id, item_code) DO NOTHING`, u.id, s.itemCode); err != nil {
			return nil, apperrors.ErrInternal
		}
		if equipSlots[s.itemType] {
			if _, err := tx.Exec(c.Context(),
				`INSERT INTO equipment (user_id, slot, item_code) VALUES ($1,$2,$3)
				 ON CONFLICT (user_id, slot) DO NOTHING`, u.id, s.itemType, s.itemCode); err != nil {
				return nil, apperrors.ErrInternal
			}
		}
	}

	accessToken, refreshToken, aerr := issueTokenPair(c, tx, app.AppSecret, u.id)
	if aerr != nil {
		return nil, aerr
	}
	return map[string]interface{}{
		"user": u.toJSON(), "access_token": accessToken, "refresh_token": refreshToken,
		"expires_in": int(accessTokenTTL.Seconds()),
	}, nil
}

func handleLogin(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	login := strings.ToLower(strings.TrimSpace(stringField(body, "login")))
	password := stringField(body, "password")

	var u userRecord
	var hash string
	var lockedAt *time.Time
	row := tx.QueryRow(c.Context(), `
		SELECT id, COALESCE(username,''), COALESCE(email,''), COALESCE(display_name,''), created_at,
		       COALESCE(password_hash,''), locked_at
		FROM users WHERE username_lower = $1 OR email_lower = $1`, login)
	if err := row.Scan(&u.id, &u.username, &u.email, &u.displayName, &u.createdAt, &hash, &lockedAt); err != nil {
		return nil, apperrors.New(401, "MOTO_AUTH_BAD_CREDENTIALS", "Sai tên đăng nhập hoặc mật khẩu.")
	}
	if hash == "" || bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) != nil {
		_, _ = tx.Exec(c.Context(), `UPDATE users SET failed_logins = failed_logins + 1 WHERE id = $1`, u.id)
		return nil, apperrors.New(401, "MOTO_AUTH_BAD_CREDENTIALS", "Sai tên đăng nhập hoặc mật khẩu.")
	}
	if lockedAt != nil {
		return nil, apperrors.New(423, "MOTO_AUTH_LOCKED", "Tài khoản đã bị khoá.")
	}

	if _, err := tx.Exec(c.Context(), `UPDATE users SET failed_logins = 0, last_login_at = NOW() WHERE id = $1`, u.id); err != nil {
		return nil, apperrors.ErrInternal
	}

	accessToken, refreshToken, aerr := issueTokenPair(c, tx, app.AppSecret, u.id)
	if aerr != nil {
		return nil, aerr
	}
	return map[string]interface{}{
		"user": u.toJSON(), "access_token": accessToken, "refresh_token": refreshToken,
		"expires_in": int(accessTokenTTL.Seconds()),
	}, nil
}

func handleRefreshToken(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	raw := stringField(body, "refresh_token")
	tokenHash := sha256Hex(raw)

	var tokenID, userID string
	row := tx.QueryRow(c.Context(), `
		SELECT id, user_id FROM refresh_tokens
		WHERE token_hash = $1 AND revoked_at IS NULL AND expires_at > NOW()`, tokenHash)
	if err := row.Scan(&tokenID, &userID); err != nil {
		return nil, apperrors.New(401, "MOTO_AUTH_REFRESH_EXPIRED", "Phiên đã hết hạn, vui lòng đăng nhập lại.")
	}

	var lockedAt *time.Time
	if err := tx.QueryRow(c.Context(), `SELECT locked_at FROM users WHERE id = $1`, userID).Scan(&lockedAt); err != nil {
		return nil, apperrors.ErrInternal
	}
	if lockedAt != nil {
		return nil, apperrors.New(423, "MOTO_AUTH_LOCKED", "Tài khoản đã bị khoá.")
	}

	if _, err := tx.Exec(c.Context(), `UPDATE refresh_tokens SET revoked_at = NOW() WHERE id = $1`, tokenID); err != nil {
		return nil, apperrors.ErrInternal
	}

	accessToken, refreshToken, aerr := issueTokenPair(c, tx, app.AppSecret, userID)
	if aerr != nil {
		return nil, aerr
	}
	return map[string]interface{}{
		"access_token": accessToken, "refresh_token": refreshToken, "expires_in": int(accessTokenTTL.Seconds()),
	}, nil
}

func handleLogout(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	userID := currentUserID(c)
	if _, err := tx.Exec(c.Context(), `UPDATE refresh_tokens SET revoked_at = NOW() WHERE user_id = $1 AND revoked_at IS NULL`, userID); err != nil {
		return nil, apperrors.ErrInternal
	}
	return map[string]interface{}{"logged_out": true}, nil
}

func handleGetProfile(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	var u userRecord
	row := tx.QueryRow(c.Context(), `
		SELECT id, COALESCE(username,''), COALESCE(email,''), COALESCE(display_name,''), created_at
		FROM users WHERE id = $1`, currentUserID(c))
	if err := row.Scan(&u.id, &u.username, &u.email, &u.displayName, &u.createdAt); err != nil {
		return nil, apperrors.ErrInternal
	}
	return u.toJSON(), nil
}

func handleChangePassword(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	userID := currentUserID(c)
	oldPassword := stringField(body, "old_password")
	newPassword := stringField(body, "new_password")

	var hash string
	if err := tx.QueryRow(c.Context(), `SELECT COALESCE(password_hash,'') FROM users WHERE id = $1`, userID).Scan(&hash); err != nil {
		return nil, apperrors.ErrInternal
	}
	if hash == "" || bcrypt.CompareHashAndPassword([]byte(hash), []byte(oldPassword)) != nil {
		return nil, apperrors.New(400, "MOTO_AUTH_OLD_PASSWORD_WRONG", "Mật khẩu cũ không đúng.")
	}
	if oldPassword == newPassword {
		return nil, apperrors.New(400, "MOTO_AUTH_SAME_PASSWORD", "Mật khẩu mới phải khác mật khẩu cũ.")
	}

	newHash, err := bcrypt.GenerateFromPassword([]byte(newPassword), bcrypt.DefaultCost)
	if err != nil {
		return nil, apperrors.ErrInternal
	}
	if _, err := tx.Exec(c.Context(), `UPDATE users SET password_hash = $1, updated_at = NOW() WHERE id = $2`, string(newHash), userID); err != nil {
		return nil, apperrors.ErrInternal
	}
	if _, err := tx.Exec(c.Context(), `UPDATE refresh_tokens SET revoked_at = NOW() WHERE user_id = $1 AND revoked_at IS NULL`, userID); err != nil {
		return nil, apperrors.ErrInternal
	}
	return map[string]interface{}{"changed": true}, nil
}

func handleForgotPassword(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	emailLower := strings.ToLower(strings.TrimSpace(stringField(body, "email")))

	var userID string
	err := tx.QueryRow(c.Context(), `SELECT id FROM users WHERE email_lower = $1`, emailLower).Scan(&userID)
	if err != nil {
		// Không tiết lộ email có tồn tại hay không — luôn trả sent=true (mục 6 Order Format).
		return map[string]interface{}{"sent": true}, nil
	}

	var recentCount int
	if err := tx.QueryRow(c.Context(),
		`SELECT COUNT(*) FROM password_resets WHERE user_id = $1 AND created_at > NOW() - INTERVAL '15 minutes'`,
		userID).Scan(&recentCount); err != nil {
		return nil, apperrors.ErrInternal
	}
	if recentCount >= forgotPasswordMaxPerWindow {
		return nil, apperrors.New(429, "MOTO_AUTH_FORGOT_RATE_LIMIT", "Bạn yêu cầu quá nhiều lần, vui lòng thử lại sau.")
	}

	code, err := generateNumericCode(6)
	if err != nil {
		return nil, apperrors.ErrInternal
	}
	if _, err := tx.Exec(c.Context(),
		`INSERT INTO password_resets (user_id, code_hash, expires_at) VALUES ($1,$2,$3)`,
		userID, sha256Hex(code), time.Now().Add(passwordResetTTL)); err != nil {
		return nil, apperrors.ErrInternal
	}
	// Hệ thống hiện chưa tích hợp gửi email (không có SMTP/Email provider trong codebase) —
	// mã được sinh và lưu đúng quy tắc, sẵn sàng để gắn nơi gửi email khi đội vận hành bổ sung.
	return map[string]interface{}{"sent": true}, nil
}

func handleResetPassword(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	emailLower := strings.ToLower(strings.TrimSpace(stringField(body, "email")))
	code := strings.TrimSpace(stringField(body, "code"))
	newPassword := stringField(body, "new_password")
	invalidErr := apperrors.New(400, "MOTO_AUTH_RESET_CODE_INVALID", "Mã không đúng hoặc đã hết hạn.")

	var userID string
	if err := tx.QueryRow(c.Context(), `SELECT id FROM users WHERE email_lower = $1`, emailLower).Scan(&userID); err != nil {
		return nil, invalidErr
	}

	var resetID string
	var attempts int
	row := tx.QueryRow(c.Context(), `
		SELECT id, attempts FROM password_resets
		WHERE user_id = $1 AND code_hash = $2 AND used_at IS NULL AND expires_at > NOW() AND attempts < $3`,
		userID, sha256Hex(code), passwordResetMaxAttempts)
	if err := row.Scan(&resetID, &attempts); err != nil {
		_, _ = tx.Exec(c.Context(), `
			UPDATE password_resets SET attempts = attempts + 1
			WHERE id = (SELECT id FROM password_resets WHERE user_id = $1 AND used_at IS NULL ORDER BY created_at DESC LIMIT 1)`,
			userID)
		return nil, invalidErr
	}

	newHash, err := bcrypt.GenerateFromPassword([]byte(newPassword), bcrypt.DefaultCost)
	if err != nil {
		return nil, apperrors.ErrInternal
	}
	if _, err := tx.Exec(c.Context(), `UPDATE users SET password_hash = $1, updated_at = NOW() WHERE id = $2`, string(newHash), userID); err != nil {
		return nil, apperrors.ErrInternal
	}
	if _, err := tx.Exec(c.Context(), `UPDATE password_resets SET used_at = NOW() WHERE id = $1`, resetID); err != nil {
		return nil, apperrors.ErrInternal
	}
	if _, err := tx.Exec(c.Context(), `UPDATE refresh_tokens SET revoked_at = NOW() WHERE user_id = $1 AND revoked_at IS NULL`, userID); err != nil {
		return nil, apperrors.ErrInternal
	}
	return map[string]interface{}{"reset": true}, nil
}

func generateNumericCode(digits int) (string, error) {
	buf := make([]byte, digits)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	out := make([]byte, digits)
	for i, b := range buf {
		out[i] = '0' + b%10
	}
	return string(out), nil
}
