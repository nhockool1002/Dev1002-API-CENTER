package kapinotes

import (
	"regexp"
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/golang-jwt/jwt/v5"
	"github.com/jackc/pgx/v5"
	"golang.org/x/crypto/bcrypt"

	apperrors "dev1002-api-center/core-api/internal/errors"
	"dev1002-api-center/core-api/internal/workspaces"
)

// userTokenTTL là thời hạn access_token cấp lúc Login — ký bằng chính app_secret của
// app này (mỗi app một khóa riêng, không chia sẻ với Admin JWT hay app khác).
const userTokenTTL = 30 * 24 * time.Hour

var usernameRegex = regexp.MustCompile(`^[a-zA-Z0-9_]{3,32}$`)

func init() {
	// Mở rộng bảng "users" (đã tạo sẵn bởi app_template) riêng cho kapinotes: thêm
	// username + password_hash để đăng nhập bằng tài khoản/mật khẩu.
	workspaces.RegisterMigration(appCode, `
		ALTER TABLE users ADD COLUMN IF NOT EXISTS username VARCHAR(32);
		ALTER TABLE users ADD COLUMN IF NOT EXISTS password_hash VARCHAR(255);
		CREATE UNIQUE INDEX IF NOT EXISTS users_username_key ON users (username);
	`)

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode:      appCode,
		EndpointCode: "SIGNUP",
		HTTPMethod:   "POST",
		RoutePath:    "/signup",
		Description:  "Đăng ký tài khoản người dùng mới bằng username/password.",
		AuthLevel:    "APP_SIGN",
		RequestSchema: []workspaces.ParamSpec{
			{Name: "username", In: "body", Type: "string", Required: true, MinLength: 3, MaxLength: 32, Description: "3-32 ký tự, chỉ gồm chữ/số/gạch dưới."},
			{Name: "password", In: "body", Type: "string", Required: true, MinLength: 8, Description: "Tối thiểu 8 ký tự."},
			{Name: "confirm_password", In: "body", Type: "string", Required: true, Description: "Phải trùng khớp với password."},
		},
		SuccessSample: map[string]interface{}{
			"user_id":  "b3f1c9a2-1234-4abc-9def-abcdef123456",
			"username": "nhutnguyen",
		},
		BusinessErrors: []workspaces.BusinessError{
			{Code: "KAPINOTES_AUTH_001", HTTPStatus: 409, Message: "Username đã tồn tại."},
			{Code: "KAPINOTES_AUTH_002", HTTPStatus: 422, Message: "Mật khẩu xác nhận không khớp."},
		},
		Changelog: []workspaces.ChangelogEntry{
			{Version: "1.0.0", Date: "2026-11-28", Note: "Khởi tạo API Đăng ký."},
		},
		Handler: handleSignup,
	})

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode:      appCode,
		EndpointCode: "LOGIN",
		HTTPMethod:   "POST",
		RoutePath:    "/login",
		Description:  "Đăng nhập bằng username/password, trả về access_token để gọi các API yêu cầu phiên đăng nhập.",
		AuthLevel:    "APP_SIGN",
		RequestSchema: []workspaces.ParamSpec{
			{Name: "username", In: "body", Type: "string", Required: true},
			{Name: "password", In: "body", Type: "string", Required: true},
		},
		SuccessSample: map[string]interface{}{
			"user_id":      "b3f1c9a2-1234-4abc-9def-abcdef123456",
			"username":     "nhutnguyen",
			"access_token": "eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9...",
			"token_type":   "Bearer",
			"expires_in":   2592000,
		},
		BusinessErrors: []workspaces.BusinessError{
			{Code: "KAPINOTES_AUTH_003", HTTPStatus: 401, Message: "Username hoặc mật khẩu không đúng."},
		},
		Changelog: []workspaces.ChangelogEntry{
			{Version: "1.0.0", Date: "2026-11-28", Note: "Khởi tạo API Đăng nhập."},
		},
		Handler: handleLogin,
	})
}

func handleSignup(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	username := strings.ToLower(strings.TrimSpace(stringField(body, "username")))
	password := stringField(body, "password")
	confirmPassword := stringField(body, "confirm_password")

	if !usernameRegex.MatchString(username) {
		return nil, apperrors.New(422, "VAL_INVALID_PARAMETERS", "Username phải 3-32 ký tự, chỉ gồm chữ/số/gạch dưới.")
	}
	if password != confirmPassword {
		return nil, apperrors.New(422, "KAPINOTES_AUTH_002", "Mật khẩu xác nhận không khớp.")
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return nil, apperrors.ErrInternal
	}

	var userID string
	row := tx.QueryRow(c.Context(), `INSERT INTO users (username, password_hash) VALUES ($1,$2) RETURNING id`, username, string(hash))
	if err := row.Scan(&userID); err != nil {
		if workspaces.IsUniqueViolation(err) {
			return nil, apperrors.New(409, "KAPINOTES_AUTH_001", "Username đã tồn tại.")
		}
		return nil, apperrors.ErrInternal
	}

	return map[string]interface{}{
		"user_id":  userID,
		"username": username,
	}, nil
}

func handleLogin(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	username := strings.ToLower(strings.TrimSpace(stringField(body, "username")))
	password := stringField(body, "password")

	var userID, hash string
	row := tx.QueryRow(c.Context(), `SELECT id, password_hash FROM users WHERE username = $1`, username)
	if err := row.Scan(&userID, &hash); err != nil {
		return nil, apperrors.New(401, "KAPINOTES_AUTH_003", "Username hoặc mật khẩu không đúng.")
	}
	if bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) != nil {
		return nil, apperrors.New(401, "KAPINOTES_AUTH_003", "Username hoặc mật khẩu không đúng.")
	}

	token, err := issueUserToken(app.AppSecret, userID)
	if err != nil {
		return nil, apperrors.ErrInternal
	}

	return map[string]interface{}{
		"user_id":      userID,
		"username":     username,
		"access_token": token,
		"token_type":   "Bearer",
		"expires_in":   int(userTokenTTL.Seconds()),
	}, nil
}

// issueUserToken ký access_token bằng app_secret của riêng app này (HMAC-SHA256) —
// Gateway (internal/middleware/gateway.go: verifyUserToken) xác thực lại bằng đúng
// app_secret đó cho mọi endpoint có require_user_jwt=true.
func issueUserToken(appSecret, userID string) (string, error) {
	claims := jwt.MapClaims{
		"sub":      userID,
		"app_code": appCode,
		"iat":      time.Now().Unix(),
		"exp":      time.Now().Add(userTokenTTL).Unix(),
	}
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	return token.SignedString([]byte(appSecret))
}

func stringField(body map[string]interface{}, key string) string {
	s, _ := body[key].(string)
	return s
}
