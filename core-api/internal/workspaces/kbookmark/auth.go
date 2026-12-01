package kbookmark

import (
	"crypto/rand"
	"encoding/hex"
	"regexp"
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/golang-jwt/jwt/v5"
	"github.com/jackc/pgx/v5"
	"golang.org/x/crypto/bcrypt"

	"dev1002-api-center/core-api/internal/cryptoutil"
	apperrors "dev1002-api-center/core-api/internal/errors"
	"dev1002-api-center/core-api/internal/workspaces"
)

// accessTokenTTL/refreshTokenTTL theo đúng đề xuất trong Order Format (02_REGISTER.md mục 6):
// accessToken ngắn hạn dùng Authorization: Bearer, refreshToken dài hạn dùng ở REFRESH_TOKEN.
const (
	accessTokenTTL  = 15 * time.Minute
	refreshTokenTTL = 30 * 24 * time.Hour
)

var emailRegex = regexp.MustCompile(`^[^\s@]+@[^\s@]+\.[^\s@]+$`)

func init() {
	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode:      appCode,
		EndpointCode: "REGISTER",
		HTTPMethod:   "POST",
		RoutePath:    "/auth/register",
		Description:  "Đăng ký tài khoản mới cho extension K-Bookmark — kích hoạt đầy đủ ngay (không có bước xác minh email).",
		AuthLevel:    "APP_SIGN",
		RequestSchema: []workspaces.ParamSpec{
			{Name: "email", In: "body", Type: "string", Required: true, MaxLength: 255, Description: "Định dạng email hợp lệ, tối đa 255 ký tự."},
			{Name: "password", In: "body", Type: "string", Required: true, MinLength: 8, MaxLength: 72, Description: "8-72 ký tự."},
			{Name: "displayName", In: "body", Type: "string", Required: true, MinLength: 2, MaxLength: 50, Description: "Tên hiển thị của user."},
		},
		SuccessSample: map[string]interface{}{
			"user": map[string]interface{}{
				"id": "u_8f3c2a1b", "email": "alice@example.com", "displayName": "Alice", "avatarUrl": nil,
			},
			"accessToken":  "eyJhbGciOi...",
			"refreshToken": "7b1c4e9a...",
		},
		BusinessErrors: []workspaces.BusinessError{
			{Code: "KBOOKMARK_AUTH_001", HTTPStatus: 409, Message: "Email này đã được đăng ký."},
		},
		Changelog: []workspaces.ChangelogEntry{
			{Version: "1.0.0", Date: "2026-12-01", Note: "Khởi tạo API đăng ký (không xác minh email)."},
		},
		Handler: handleRegister,
	})

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode:      appCode,
		EndpointCode: "LOGIN",
		HTTPMethod:   "POST",
		RoutePath:    "/auth/login",
		Description:  "Đăng nhập bằng email/password, nhận accessToken + refreshToken.",
		AuthLevel:    "APP_SIGN",
		RequestSchema: []workspaces.ParamSpec{
			{Name: "email", In: "body", Type: "string", Required: true},
			{Name: "password", In: "body", Type: "string", Required: true},
		},
		SuccessSample: map[string]interface{}{
			"user": map[string]interface{}{
				"id": "u_8f3c2a1b", "email": "alice@example.com", "displayName": "Alice", "avatarUrl": nil,
			},
			"accessToken":  "eyJhbGciOi...",
			"refreshToken": "7b1c4e9a...",
		},
		BusinessErrors: []workspaces.BusinessError{
			{Code: "KBOOKMARK_AUTH_003", HTTPStatus: 401, Message: "Email hoặc mật khẩu không đúng."},
		},
		Changelog: []workspaces.ChangelogEntry{
			{Version: "1.0.0", Date: "2026-12-01", Note: "Khởi tạo API đăng nhập."},
		},
		Handler: handleLogin,
	})

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode:      appCode,
		EndpointCode: "REFRESH_TOKEN",
		HTTPMethod:   "POST",
		RoutePath:    "/auth/refresh",
		Description:  "Đổi refreshToken còn hạn lấy 1 cặp accessToken+refreshToken mới (rotation — token cũ bị vô hiệu ngay).",
		AuthLevel:    "APP_SIGN",
		RequestSchema: []workspaces.ParamSpec{
			{Name: "refreshToken", In: "body", Type: "string", Required: true},
		},
		SuccessSample: map[string]interface{}{
			"user": map[string]interface{}{
				"id": "u_8f3c2a1b", "email": "alice@example.com", "displayName": "Alice", "avatarUrl": nil,
			},
			"accessToken":  "eyJhbGciOi...",
			"refreshToken": "a92fd01c...",
		},
		BusinessErrors: []workspaces.BusinessError{
			{Code: "KBOOKMARK_AUTH_005", HTTPStatus: 401, Message: "Phiên đăng nhập đã hết hạn, vui lòng đăng nhập lại."},
		},
		Changelog: []workspaces.ChangelogEntry{
			{Version: "1.0.0", Date: "2026-12-01", Note: "Khởi tạo API refresh token (rotation)."},
		},
		Handler: handleRefreshToken,
	})

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode:      appCode,
		EndpointCode: "LOGOUT",
		HTTPMethod:   "POST",
		RoutePath:    "/auth/logout",
		Description:  "Thu hồi đúng 1 refreshToken (đăng xuất đúng thiết bị/phiên đang gọi), không đụng các phiên khác.",
		AuthLevel:    "APP_SIGN",
		RequestSchema: []workspaces.ParamSpec{
			{Name: "refreshToken", In: "body", Type: "string", Required: true},
		},
		SuccessSample: map[string]interface{}{"message": "Đã đăng xuất."},
		Changelog: []workspaces.ChangelogEntry{
			{Version: "1.0.0", Date: "2026-12-01", Note: "Khởi tạo API đăng xuất."},
		},
		Handler: handleLogout,
	})
}

type userRecord struct {
	id          string
	email       string
	displayName string
	avatarURL   *string
}

func (u userRecord) toResponse() map[string]interface{} {
	var avatar interface{}
	if u.avatarURL != nil {
		avatar = *u.avatarURL
	}
	return map[string]interface{}{
		"id":          u.id,
		"email":       u.email,
		"displayName": u.displayName,
		"avatarUrl":   avatar,
	}
}

func handleRegister(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	email := strings.ToLower(strings.TrimSpace(stringField(body, "email")))
	password := stringField(body, "password")
	displayName := strings.TrimSpace(stringField(body, "displayName"))

	if !emailRegex.MatchString(email) {
		return nil, apperrors.New(422, "VAL_INVALID_PARAMETERS", "Email không đúng định dạng.")
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return nil, apperrors.ErrInternal
	}

	var u userRecord
	u.email = email
	u.displayName = displayName
	row := tx.QueryRow(c.Context(),
		`INSERT INTO users (email, password_hash, display_name) VALUES ($1,$2,$3) RETURNING id`,
		email, string(hash), displayName)
	if err := row.Scan(&u.id); err != nil {
		if workspaces.IsUniqueViolation(err) {
			return nil, apperrors.New(409, "KBOOKMARK_AUTH_001", "Email này đã được đăng ký.")
		}
		return nil, apperrors.ErrInternal
	}

	accessToken, refreshToken, aerr := issueTokenPair(c, tx, app.AppSecret, u.id)
	if aerr != nil {
		return nil, aerr
	}

	return map[string]interface{}{
		"user":         u.toResponse(),
		"accessToken":  accessToken,
		"refreshToken": refreshToken,
	}, nil
}

func handleLogin(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	email := strings.ToLower(strings.TrimSpace(stringField(body, "email")))
	password := stringField(body, "password")

	var u userRecord
	var hash string
	row := tx.QueryRow(c.Context(),
		`SELECT id, email, COALESCE(display_name,''), avatar_url, password_hash FROM users WHERE LOWER(email) = $1`, email)
	if err := row.Scan(&u.id, &u.email, &u.displayName, &u.avatarURL, &hash); err != nil {
		return nil, apperrors.New(401, "KBOOKMARK_AUTH_003", "Email hoặc mật khẩu không đúng.")
	}
	if bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) != nil {
		return nil, apperrors.New(401, "KBOOKMARK_AUTH_003", "Email hoặc mật khẩu không đúng.")
	}

	// Mỗi lần LOGIN thành công tạo 1 phiên refreshToken mới, KHÔNG huỷ các phiên khác
	// (user có thể đăng nhập cùng lúc trên nhiều máy — đúng Order Format mục 6).
	accessToken, refreshToken, aerr := issueTokenPair(c, tx, app.AppSecret, u.id)
	if aerr != nil {
		return nil, aerr
	}

	return map[string]interface{}{
		"user":         u.toResponse(),
		"accessToken":  accessToken,
		"refreshToken": refreshToken,
	}, nil
}

func handleRefreshToken(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	raw := stringField(body, "refreshToken")
	tokenHash := cryptoutil.SHA256Hex([]byte(raw))

	var tokenID, userID string
	row := tx.QueryRow(c.Context(), `
		SELECT id, user_id FROM refresh_tokens
		WHERE token_hash = $1 AND revoked_at IS NULL AND expires_at > NOW()`, tokenHash)
	if err := row.Scan(&tokenID, &userID); err != nil {
		return nil, apperrors.New(401, "KBOOKMARK_AUTH_005", "Phiên đăng nhập đã hết hạn, vui lòng đăng nhập lại.")
	}

	var u userRecord
	row = tx.QueryRow(c.Context(), `SELECT id, email, COALESCE(display_name,''), avatar_url FROM users WHERE id = $1`, userID)
	if err := row.Scan(&u.id, &u.email, &u.displayName, &u.avatarURL); err != nil {
		return nil, apperrors.ErrInternal
	}

	// Rotation: token cũ bị vô hiệu ngay, dù lần gọi này có thành công tạo token mới hay không.
	if _, err := tx.Exec(c.Context(), `UPDATE refresh_tokens SET revoked_at = NOW() WHERE id = $1`, tokenID); err != nil {
		return nil, apperrors.ErrInternal
	}

	accessToken, refreshToken, aerr := issueTokenPair(c, tx, app.AppSecret, u.id)
	if aerr != nil {
		return nil, aerr
	}

	return map[string]interface{}{
		"user":         u.toResponse(),
		"accessToken":  accessToken,
		"refreshToken": refreshToken,
	}, nil
}

func handleLogout(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	raw := stringField(body, "refreshToken")
	tokenHash := cryptoutil.SHA256Hex([]byte(raw))

	// Không tồn tại/đã bị thu hồi từ trước vẫn trả thành công (Order Format mục 5) —
	// mục đích "phiên đó không còn hiệu lực" đã đạt được, không cần báo lỗi.
	if _, err := tx.Exec(c.Context(),
		`UPDATE refresh_tokens SET revoked_at = NOW() WHERE token_hash = $1 AND revoked_at IS NULL`, tokenHash); err != nil {
		return nil, apperrors.ErrInternal
	}

	return map[string]interface{}{"message": "Đã đăng xuất."}, nil
}

// issueTokenPair cấp accessToken (JWT ngắn hạn, ký bằng app_secret riêng của kbookmark) +
// refreshToken (chuỗi ngẫu nhiên dài hạn, lưu DB dưới dạng băm SHA-256 — không bao giờ lưu
// giá trị gốc, giống cách lưu password_hash, để lộ DB không đồng nghĩa lộ token dùng được).
func issueTokenPair(c *fiber.Ctx, tx pgx.Tx, appSecret, userID string) (accessToken, refreshToken string, aerr *apperrors.AppError) {
	claims := jwt.MapClaims{
		"sub":      userID,
		"app_code": appCode,
		"iat":      time.Now().Unix(),
		"exp":      time.Now().Add(accessTokenTTL).Unix(),
	}
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	accessToken, err := token.SignedString([]byte(appSecret))
	if err != nil {
		return "", "", apperrors.ErrInternal
	}

	refreshToken, err = generateRefreshToken()
	if err != nil {
		return "", "", apperrors.ErrInternal
	}
	tokenHash := cryptoutil.SHA256Hex([]byte(refreshToken))
	if _, err := tx.Exec(c.Context(),
		`INSERT INTO refresh_tokens (user_id, token_hash, expires_at) VALUES ($1,$2,$3)`,
		userID, tokenHash, time.Now().Add(refreshTokenTTL)); err != nil {
		return "", "", apperrors.ErrInternal
	}

	return accessToken, refreshToken, nil
}

func generateRefreshToken() (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}

func stringField(body map[string]interface{}, key string) string {
	s, _ := body[key].(string)
	return s
}
