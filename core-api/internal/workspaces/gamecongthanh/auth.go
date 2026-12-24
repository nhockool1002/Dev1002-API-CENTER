// Package gamecongthanh (auth.go) — Nhóm Auth: REGISTER, LOGIN, REFRESH_TOKEN, LOGOUT
// (API 1-4 trong gamecongthanh_api_orders.md batch 1).
package gamecongthanh

import (
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/jackc/pgx/v5"
	"golang.org/x/crypto/bcrypt"

	apperrors "dev1002-api-center/core-api/internal/errors"
	"dev1002-api-center/core-api/internal/workspaces"
)

func init() {
	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "REGISTER", HTTPMethod: "POST", RoutePath: "/auth/register",
		Description: "Tạo tài khoản mới + ví trống (0 kim_ngan). Thành KHÔNG được tạo ở đây — tạo lúc gọi PUT_CITY lần đầu.",
		AuthLevel:   "APP_SIGN",
		RequestSchema: []workspaces.ParamSpec{
			{Name: "username", In: "body", Type: "string", Required: true, MinLength: 3, MaxLength: 20},
			{Name: "email", In: "body", Type: "string", Required: true, MaxLength: 120},
			{Name: "password", In: "body", Type: "string", Required: true, MinLength: 6, MaxLength: 64},
			{Name: "display_name", In: "body", Type: "string", MinLength: 1, MaxLength: 24},
		},
		SuccessSample: map[string]interface{}{
			"user":         map[string]interface{}{"id": "uuid", "username": "general_ly", "email": "ly@example.com", "display_name": "general_ly", "created_at": "2026-12-24T16:00:00Z"},
			"access_token": "...", "refresh_token": "...", "expires_in": 3600, "first_login": true,
		},
		BusinessErrors: []workspaces.BusinessError{
			{Code: "CITADEL_AUTH_USERNAME_TAKEN", HTTPStatus: 409, Message: "Tên đăng nhập này đã có người dùng."},
			{Code: "CITADEL_AUTH_EMAIL_TAKEN", HTTPStatus: 409, Message: "Email này đã được đăng ký."},
		},
		Changelog: []workspaces.ChangelogEntry{{Version: "1.0.0", Date: "2026-12-24", Note: "Khởi tạo đăng ký."}},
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
			"user":         map[string]interface{}{"id": "uuid", "username": "general_ly", "email": "ly@example.com", "display_name": "general_ly", "created_at": "2026-12-24T16:00:00Z"},
			"access_token": "...", "refresh_token": "...", "expires_in": 3600, "first_login": false,
		},
		BusinessErrors: []workspaces.BusinessError{
			{Code: "CITADEL_AUTH_BAD_CREDENTIALS", HTTPStatus: 401, Message: "Sai tên đăng nhập hoặc mật khẩu."},
			{Code: "CITADEL_AUTH_LOCKED", HTTPStatus: 423, Message: "Tài khoản đã bị khoá."},
		},
		Changelog: []workspaces.ChangelogEntry{{Version: "1.0.0", Date: "2026-12-24", Note: "Khởi tạo đăng nhập."}},
		Handler:   handleLogin,
	})

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "REFRESH_TOKEN", HTTPMethod: "POST", RoutePath: "/auth/refresh",
		Description: "Đổi refresh_token còn hạn lấy cặp token mới (rotation — token cũ mất hiệu lực).",
		AuthLevel:   "APP_SIGN",
		RequestSchema: []workspaces.ParamSpec{
			{Name: "refresh_token", In: "body", Type: "string", Required: true},
		},
		SuccessSample: map[string]interface{}{"access_token": "...", "refresh_token": "...", "expires_in": 3600},
		BusinessErrors: []workspaces.BusinessError{
			{Code: "CITADEL_AUTH_REFRESH_EXPIRED", HTTPStatus: 401, Message: "Phiên đã hết hạn, vui lòng đăng nhập lại."},
		},
		Changelog: []workspaces.ChangelogEntry{{Version: "1.0.0", Date: "2026-12-24", Note: "Khởi tạo refresh token."}},
		Handler:   handleRefreshToken,
	})

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "LOGOUT", HTTPMethod: "POST", RoutePath: "/auth/logout",
		Description: "Đăng xuất — huỷ refresh_token được chỉ định.",
		AuthLevel:   "APP_SIGN_USER_JWT", RequireUserJWT: true,
		RequestSchema: []workspaces.ParamSpec{
			{Name: "refresh_token", In: "body", Type: "string", Required: true},
		},
		SuccessSample: map[string]interface{}{"logged_out": true},
		Changelog:     []workspaces.ChangelogEntry{{Version: "1.0.0", Date: "2026-12-24", Note: "Khởi tạo đăng xuất."}},
		Handler:       handleLogout,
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
		return nil, apperrors.New(409, "CITADEL_AUTH_USERNAME_TAKEN", "Tên đăng nhập này đã có người dùng.")
	}
	if err := tx.QueryRow(c.Context(), `SELECT EXISTS(SELECT 1 FROM users WHERE email_lower = $1)`, emailLower).Scan(&exists); err != nil {
		return nil, apperrors.ErrInternal
	}
	if exists {
		return nil, apperrors.New(409, "CITADEL_AUTH_EMAIL_TAKEN", "Email này đã được đăng ký.")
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
			return nil, apperrors.New(409, "CITADEL_AUTH_USERNAME_TAKEN", "Tên đăng nhập này đã có người dùng.")
		}
		return nil, apperrors.ErrInternal
	}

	if _, err := tx.Exec(c.Context(), `INSERT INTO wallets (user_id, kim_ngan) VALUES ($1, 0)`, u.id); err != nil {
		return nil, apperrors.ErrInternal
	}

	accessToken, refreshToken, aerr := issueTokenPair(c, tx, app.AppSecret, u.id)
	if aerr != nil {
		return nil, aerr
	}
	return map[string]interface{}{
		"user": u.toJSON(), "access_token": accessToken, "refresh_token": refreshToken,
		"expires_in": int(accessTokenTTL.Seconds()), "first_login": true,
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
		return nil, apperrors.New(401, "CITADEL_AUTH_BAD_CREDENTIALS", "Sai tên đăng nhập hoặc mật khẩu.")
	}
	if hash == "" || bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) != nil {
		_, _ = tx.Exec(c.Context(), `UPDATE users SET failed_logins = failed_logins + 1 WHERE id = $1`, u.id)
		return nil, apperrors.New(401, "CITADEL_AUTH_BAD_CREDENTIALS", "Sai tên đăng nhập hoặc mật khẩu.")
	}
	if lockedAt != nil {
		return nil, apperrors.New(423, "CITADEL_AUTH_LOCKED", "Tài khoản đã bị khoá.")
	}

	if _, err := tx.Exec(c.Context(), `UPDATE users SET failed_logins = 0, last_login_at = NOW() WHERE id = $1`, u.id); err != nil {
		return nil, apperrors.ErrInternal
	}

	var hasIdentity bool
	if err := tx.QueryRow(c.Context(), `SELECT EXISTS(SELECT 1 FROM identities WHERE user_id = $1)`, u.id).Scan(&hasIdentity); err != nil {
		return nil, apperrors.ErrInternal
	}

	accessToken, refreshToken, aerr := issueTokenPair(c, tx, app.AppSecret, u.id)
	if aerr != nil {
		return nil, aerr
	}
	return map[string]interface{}{
		"user": u.toJSON(), "access_token": accessToken, "refresh_token": refreshToken,
		"expires_in": int(accessTokenTTL.Seconds()), "first_login": !hasIdentity,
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
		return nil, apperrors.New(401, "CITADEL_AUTH_REFRESH_EXPIRED", "Phiên đã hết hạn, vui lòng đăng nhập lại.")
	}

	var lockedAt *time.Time
	if err := tx.QueryRow(c.Context(), `SELECT locked_at FROM users WHERE id = $1`, userID).Scan(&lockedAt); err != nil {
		return nil, apperrors.ErrInternal
	}
	if lockedAt != nil {
		return nil, apperrors.New(423, "CITADEL_AUTH_LOCKED", "Tài khoản đã bị khoá.")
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
	raw := stringField(body, "refresh_token")
	if _, err := tx.Exec(c.Context(),
		`UPDATE refresh_tokens SET revoked_at = NOW() WHERE user_id = $1 AND token_hash = $2 AND revoked_at IS NULL`,
		userID, sha256Hex(raw)); err != nil {
		return nil, apperrors.ErrInternal
	}
	return map[string]interface{}{"logged_out": true}, nil
}
