// auth.go — Nhóm "Xác thực & Tài khoản" (API #1-#10 của order doc): AUTH_LOGIN_APPLE,
// AUTH_LOGIN_GOOGLE, AUTH_EMAIL_REQUEST_OTP, AUTH_EMAIL_VERIFY_OTP, AUTH_REFRESH_TOKEN,
// AUTH_LOGOUT, IMPORT_GUEST_DATA, REQUEST_DATA_EXPORT, GET_DATA_EXPORT_STATUS, DELETE_ACCOUNT.
//
// GHI CHÚ QUAN TRỌNG (giới hạn môi trường DEV, cần đội dev xác nhận trước khi lên Production):
//  1. verifyOIDCIDToken (oauthverify.go) xác minh CHỮ KÝ thật qua JWKS công khai của Apple/
//     Google — chạy đúng với token thật. KHÔNG kiểm tra `aud` (bundle id iOS/Android/Web hay
//     OAuth Client ID thật của Stampa) vì core.apps chưa có nơi lưu các giá trị này — tạm đọc
//     từ app_configs (key "oauth_apple"/"oauth_google"); để trống thì bỏ qua kiểm tra aud (chỉ
//     xác minh chữ ký + hạn dùng). Điền giá trị thật qua Admin Dashboard > Data Browser trước
//     khi phát hành.
//  2. AUTH_EMAIL_REQUEST_OTP: hệ thống CHƯA có dịch vụ gửi email thật (không SMTP/SES nào có
//     sẵn trong dev1002-api-center) — sendOTPEmail() hiện chỉ log ra stdout server. Cần tích
//     hợp nhà cung cấp email thật trước khi ra mắt.
//  3. DELETE_ACCOUNT: đọc kỹ cả note của API #10 ("đăng nhập lại trong 30 ngày = huỷ xoá") lẫn
//     bảng lỗi của AUTH_LOGIN_APPLE (liệt kê STAMPA_ACCOUNT_PENDING_DELETE như 1 lỗi 409) — 2 chỗ
//     hơi mâu thuẫn. Chọn diễn giải: login thành công SẼ tự huỷ pending_delete (đúng lời note của
//     API #10, cụ thể hơn), is_new_user luôn false trong trường hợp này; STAMPA_ACCOUNT_PENDING_DELETE
//     vẫn được khai báo trong BusinessErrors cho tài liệu nhưng KHÔNG được trả về từ code (khoá/mất
//     quyền truy cập không phải là điều cần chặn ở bước login — ngược lại, login chính là hành
//     động huỷ xoá). Flag rõ với người dùng để xác nhận lại nếu muốn hành vi khác.
package stampaapp

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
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
		AppCode: appCode, EndpointCode: "AUTH_LOGIN_APPLE", HTTPMethod: "POST", RoutePath: "/auth/apple",
		Description: "Đăng nhập/tạo Hộ chiếu bằng Sign in with Apple.",
		AuthLevel:   "APP_SIGN",
		RequestSchema: []workspaces.ParamSpec{
			{Name: "identity_token", In: "body", Type: "string", Required: true, MaxLength: 4096},
			{Name: "authorization_code", In: "body", Type: "string", MaxLength: 512},
			{Name: "full_name", In: "body", Type: "string", MaxLength: 80},
			{Name: "device_id", In: "body", Type: "string", Required: true, MinLength: 8, MaxLength: 64},
			{Name: "platform", In: "body", Type: "string", Required: true, Enum: []string{"ios", "android"}},
			{Name: "app_version", In: "body", Type: "string", Required: true, MaxLength: 30},
			{Name: "locale", In: "body", Type: "string", Enum: []string{"vi", "en"}},
		},
		BusinessErrors: []workspaces.BusinessError{
			{Code: "STAMPA_APPLE_TOKEN_INVALID", HTTPStatus: 401, Message: "Không xác thực được tài khoản Apple. Vui lòng thử lại."},
			{Code: "STAMPA_ACCOUNT_LOCKED", HTTPStatus: 403, Message: "Tài khoản này đã bị khoá. Liên hệ hỗ trợ để biết thêm."},
			{Code: "STAMPA_ACCOUNT_PENDING_DELETE", HTTPStatus: 409, Message: "Tài khoản đang chờ xoá. Đăng nhập lại để huỷ yêu cầu xoá?"},
		},
		Handler: handleLoginApple,
	})

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "AUTH_LOGIN_GOOGLE", HTTPMethod: "POST", RoutePath: "/auth/google",
		Description: "Đăng nhập/tạo Hộ chiếu bằng Google Sign-In.",
		AuthLevel:   "APP_SIGN",
		RequestSchema: []workspaces.ParamSpec{
			{Name: "id_token", In: "body", Type: "string", Required: true, MaxLength: 4096},
			{Name: "device_id", In: "body", Type: "string", Required: true, MinLength: 8, MaxLength: 64},
			{Name: "platform", In: "body", Type: "string", Required: true, Enum: []string{"ios", "android"}},
			{Name: "app_version", In: "body", Type: "string", Required: true, MaxLength: 30},
			{Name: "locale", In: "body", Type: "string", Enum: []string{"vi", "en"}},
		},
		BusinessErrors: []workspaces.BusinessError{
			{Code: "STAMPA_GOOGLE_TOKEN_INVALID", HTTPStatus: 401, Message: "Không xác thực được tài khoản Google. Vui lòng thử lại."},
			{Code: "STAMPA_ACCOUNT_LOCKED", HTTPStatus: 403, Message: "Tài khoản này đã bị khoá. Liên hệ hỗ trợ để biết thêm."},
		},
		Handler: handleLoginGoogle,
	})

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "AUTH_REGISTER", HTTPMethod: "POST", RoutePath: "/auth/register",
		Description: "Đăng ký tài khoản bằng username/email + mật khẩu, trả token luôn (issue stamppaapp#4, ưu tiên 1).",
		AuthLevel:   "APP_SIGN",
		RequestSchema: []workspaces.ParamSpec{
			{Name: "username", In: "body", Type: "string", Required: true, MinLength: 3, MaxLength: 30},
			{Name: "email", In: "body", Type: "string", Required: true, MaxLength: 254},
			{Name: "password", In: "body", Type: "string", Required: true, MinLength: 8, MaxLength: 64},
			{Name: "device_id", In: "body", Type: "string", Required: true, MinLength: 8, MaxLength: 64},
			{Name: "platform", In: "body", Type: "string", Required: true, Enum: []string{"ios", "android"}},
			{Name: "app_version", In: "body", Type: "string", Required: true, MaxLength: 30},
			{Name: "locale", In: "body", Type: "string", Enum: []string{"vi", "en"}},
		},
		BusinessErrors: []workspaces.BusinessError{
			{Code: "STAMPA_USERNAME_TAKEN", HTTPStatus: 409, Message: "Username đã có người dùng."},
			{Code: "STAMPA_USERNAME_INVALID", HTTPStatus: 422, Message: "Username không hợp lệ."},
			{Code: "STAMPA_EMAIL_TAKEN", HTTPStatus: 409, Message: "Email này đã được đăng ký."},
		},
		Handler: handleRegisterPassword,
	})

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "AUTH_LOGIN_PASSWORD", HTTPMethod: "POST", RoutePath: "/auth/login",
		Description: "Đăng nhập bằng username hoặc email + mật khẩu (issue stamppaapp#4, ưu tiên 1).",
		AuthLevel:   "APP_SIGN",
		RequestSchema: []workspaces.ParamSpec{
			{Name: "login", In: "body", Type: "string", Required: true, MinLength: 3, MaxLength: 254},
			{Name: "password", In: "body", Type: "string", Required: true, MaxLength: 64},
			{Name: "device_id", In: "body", Type: "string", Required: true, MinLength: 8, MaxLength: 64},
			{Name: "platform", In: "body", Type: "string", Required: true, Enum: []string{"ios", "android"}},
			{Name: "app_version", In: "body", Type: "string", Required: true, MaxLength: 30},
			{Name: "locale", In: "body", Type: "string", Enum: []string{"vi", "en"}},
		},
		BusinessErrors: []workspaces.BusinessError{
			{Code: "STAMPA_BAD_CREDENTIALS", HTTPStatus: 401, Message: "Sai tên đăng nhập hoặc mật khẩu."},
			{Code: "STAMPA_LOGIN_LIMIT", HTTPStatus: 429, Message: "Bạn đã thử quá nhiều lần. Vui lòng thử lại sau."},
			{Code: "STAMPA_ACCOUNT_LOCKED", HTTPStatus: 403, Message: "Tài khoản này đã bị khoá. Liên hệ hỗ trợ để biết thêm."},
		},
		Handler: handleLoginPassword,
	})

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "AUTH_EMAIL_REQUEST_OTP", HTTPMethod: "POST", RoutePath: "/auth/email/otp",
		Description: "Bước 1 đăng nhập Email không mật khẩu: gửi mã OTP 6 số.",
		AuthLevel:   "APP_SIGN",
		RequestSchema: []workspaces.ParamSpec{
			{Name: "email", In: "body", Type: "string", Required: true, MaxLength: 254},
			{Name: "locale", In: "body", Type: "string", Enum: []string{"vi", "en"}},
			{Name: "device_id", In: "body", Type: "string", Required: true, MinLength: 8, MaxLength: 64},
		},
		BusinessErrors: []workspaces.BusinessError{
			{Code: "STAMPA_OTP_TOO_SOON", HTTPStatus: 429, Message: "Vui lòng đợi {resend_after} giây rồi gửi lại mã."},
			{Code: "STAMPA_OTP_LIMIT", HTTPStatus: 429, Message: "Bạn đã yêu cầu quá nhiều mã. Thử lại sau 1 giờ."},
		},
		Handler: handleEmailRequestOTP,
	})

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "AUTH_EMAIL_VERIFY_OTP", HTTPMethod: "POST", RoutePath: "/auth/email/verify",
		Description: "Bước 2 đăng nhập Email: xác minh mã OTP.",
		AuthLevel:   "APP_SIGN",
		RequestSchema: []workspaces.ParamSpec{
			{Name: "email", In: "body", Type: "string", Required: true, MaxLength: 254},
			{Name: "otp", In: "body", Type: "string", Required: true, MinLength: 6, MaxLength: 6},
			{Name: "device_id", In: "body", Type: "string", Required: true, MinLength: 8, MaxLength: 64},
			{Name: "platform", In: "body", Type: "string", Required: true, Enum: []string{"ios", "android"}},
			{Name: "app_version", In: "body", Type: "string", Required: true, MaxLength: 30},
		},
		BusinessErrors: []workspaces.BusinessError{
			{Code: "STAMPA_OTP_INVALID", HTTPStatus: 400, Message: "Mã xác nhận không đúng."},
			{Code: "STAMPA_OTP_EXPIRED", HTTPStatus: 410, Message: "Mã xác nhận đã hết hạn. Vui lòng gửi lại mã mới."},
			{Code: "STAMPA_ACCOUNT_LOCKED", HTTPStatus: 403, Message: "Tài khoản này đã bị khoá. Liên hệ hỗ trợ để biết thêm."},
		},
		Handler: handleEmailVerifyOTP,
	})

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "AUTH_REFRESH_TOKEN", HTTPMethod: "POST", RoutePath: "/auth/refresh",
		Description: "Gia hạn phiên đăng nhập bằng refresh token (rotation).",
		AuthLevel:   "APP_SIGN",
		RequestSchema: []workspaces.ParamSpec{
			{Name: "refresh_token", In: "body", Type: "string", Required: true, MaxLength: 512},
			{Name: "device_id", In: "body", Type: "string", Required: true, MinLength: 8, MaxLength: 64},
		},
		BusinessErrors: []workspaces.BusinessError{
			{Code: "STAMPA_REFRESH_INVALID", HTTPStatus: 401, Message: "Phiên đăng nhập đã hết hạn. Vui lòng đăng nhập lại."},
		},
		Handler: handleRefreshToken,
	})

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "AUTH_LOGOUT", HTTPMethod: "POST", RoutePath: "/auth/logout",
		Description: "Đăng xuất khỏi thiết bị hiện tại (hoặc mọi thiết bị).",
		AuthLevel:   "APP_SIGN_USER_JWT", RequireUserJWT: true,
		RequestSchema: []workspaces.ParamSpec{
			{Name: "device_id", In: "body", Type: "string", Required: true, MinLength: 8, MaxLength: 64},
			{Name: "all_devices", In: "body", Type: "boolean"},
		},
		Handler: handleLogout,
	})

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "IMPORT_GUEST_DATA", HTTPMethod: "POST", RoutePath: "/me/import-guest",
		Description: "Gộp dữ liệu đã tạo khi dùng chế độ khách vào tài khoản vừa đăng nhập.",
		AuthLevel:   "APP_SIGN_USER_JWT", RequireUserJWT: true,
		RequestSchema: []workspaces.ParamSpec{
			{Name: "stamps", In: "body", Type: "array"},
			{Name: "trips", In: "body", Type: "array"},
			{Name: "checkins", In: "body", Type: "array"},
			{Name: "wishlist_place_ids", In: "body", Type: "array"},
		},
		BusinessErrors: []workspaces.BusinessError{
			{Code: "STAMPA_IMPORT_TOO_LARGE", HTTPStatus: 413, Message: "Dữ liệu quá lớn để đồng bộ một lần."},
			{Code: "STAMPA_DESTINATION_UNKNOWN", HTTPStatus: 422, Message: "Một số con dấu không hợp lệ đã được bỏ qua."},
		},
		Handler: handleImportGuestData,
	})

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "REQUEST_DATA_EXPORT", HTTPMethod: "POST", RoutePath: "/me/export",
		Description: "Tạo job xuất toàn bộ dữ liệu cá nhân (GDPR/PDPA/NĐ13).",
		AuthLevel:   "APP_SIGN_USER_JWT", RequireUserJWT: true,
		RequestSchema: []workspaces.ParamSpec{
			{Name: "format", In: "body", Type: "string", Enum: []string{"zip_json", "zip_gpx"}},
		},
		BusinessErrors: []workspaces.BusinessError{
			{Code: "STAMPA_EXPORT_IN_PROGRESS", HTTPStatus: 409, Message: "Yêu cầu xuất dữ liệu trước đó đang được xử lý."},
			{Code: "STAMPA_EXPORT_LIMIT", HTTPStatus: 429, Message: "Bạn chỉ có thể xuất dữ liệu 1 lần mỗi ngày."},
		},
		Handler: handleRequestDataExport,
	})

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "GET_DATA_EXPORT_STATUS", HTTPMethod: "GET", RoutePath: "/me/export",
		Description: "Xem trạng thái yêu cầu xuất dữ liệu gần nhất.",
		AuthLevel:   "APP_SIGN_USER_JWT", RequireUserJWT: true,
		BusinessErrors: []workspaces.BusinessError{
			{Code: "STAMPA_EXPORT_NOT_FOUND", HTTPStatus: 404, Message: "Bạn chưa có yêu cầu xuất dữ liệu nào."},
		},
		Handler: handleGetDataExportStatus,
	})

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "DELETE_ACCOUNT", HTTPMethod: "DELETE", RoutePath: "/me",
		Description: "Xoá tài khoản (chờ 30 ngày trước khi xoá vĩnh viễn).",
		AuthLevel:   "APP_SIGN_USER_JWT", RequireUserJWT: true,
		RequestSchema: []workspaces.ParamSpec{
			{Name: "confirm_text", In: "body", Type: "string", Required: true},
			{Name: "reason", In: "body", Type: "string", MaxLength: 300},
		},
		BusinessErrors: []workspaces.BusinessError{
			{Code: "STAMPA_DELETE_CONFIRM_MISMATCH", HTTPStatus: 400, Message: "Vui lòng nhập đúng chữ XOA để xác nhận."},
		},
		Handler: handleDeleteAccount,
	})
}

func handleLoginApple(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	identityToken := stringField(body, "identity_token")
	fullName := stringField(body, "full_name")
	deviceID := stringField(body, "device_id")
	platform := stringField(body, "platform")

	auds := configuredAudiences(c, tx, "oauth_apple")
	claims, err := verifyOIDCIDToken(appleJWKSURL, identityToken, auds)
	if err != nil {
		return nil, apperrors.New(401, "STAMPA_APPLE_TOKEN_INVALID", "Không xác thực được tài khoản Apple. Vui lòng thử lại.")
	}
	sub, _ := claims["sub"].(string)
	email, _ := claims["email"].(string)
	if sub == "" {
		return nil, apperrors.New(401, "STAMPA_APPLE_TOKEN_INVALID", "Không xác thực được tài khoản Apple. Vui lòng thử lại.")
	}

	return finishLogin(c, tx, app, finishLoginInput{
		provider: "apple", providerUID: sub, email: email, fullName: fullName,
		deviceID: deviceID, platform: platform,
	})
}

func handleLoginGoogle(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	idToken := stringField(body, "id_token")
	deviceID := stringField(body, "device_id")
	platform := stringField(body, "platform")

	auds := configuredAudiences(c, tx, "oauth_google")
	claims, err := verifyOIDCIDToken(googleJWKSURL, idToken, auds)
	if err != nil {
		return nil, apperrors.New(401, "STAMPA_GOOGLE_TOKEN_INVALID", "Không xác thực được tài khoản Google. Vui lòng thử lại.")
	}
	sub, _ := claims["sub"].(string)
	email, _ := claims["email"].(string)
	name, _ := claims["name"].(string)
	if sub == "" {
		return nil, apperrors.New(401, "STAMPA_GOOGLE_TOKEN_INVALID", "Không xác thực được tài khoản Google. Vui lòng thử lại.")
	}

	return finishLogin(c, tx, app, finishLoginInput{
		provider: "google", providerUID: sub, email: email, fullName: name,
		deviceID: deviceID, platform: platform,
	})
}

// configuredAudiences đọc danh sách aud hợp lệ (bundle id Apple / OAuth Client ID Google) từ
// app_configs — xem ghi chú #1 đầu file. Trả rỗng (bỏ qua kiểm tra aud) nếu chưa cấu hình.
func configuredAudiences(c *fiber.Ctx, tx pgx.Tx, key string) []string {
	var raw []string
	rows, err := tx.Query(c.Context(), `SELECT value FROM app_configs WHERE key = $1`, key)
	if err != nil {
		return nil
	}
	defer rows.Close()
	if rows.Next() {
		var value struct {
			Audiences []string `json:"audiences"`
		}
		if err := rows.Scan(&value); err == nil {
			raw = value.Audiences
		}
	}
	return raw
}

type finishLoginInput struct {
	provider    string
	providerUID string
	email       string
	fullName    string
	deviceID    string
	platform    string
}

// finishLogin tạo user mới (hoặc gộp vào user đã có cùng email) rồi cấp token — dùng chung bởi
// Apple/Google/Email login. Gộp theo email (case-insensitive) khi provider mới đăng nhập lần
// đầu nhưng email đã có tài khoản khác (đúng note AUTH_LOGIN_GOOGLE: "liên kết vào cùng user").
func finishLogin(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, in finishLoginInput) (interface{}, *apperrors.AppError) {
	ctx := c.Context()
	emailLower := strings.ToLower(strings.TrimSpace(in.email))

	var userID string
	err := tx.QueryRow(ctx, `SELECT user_id FROM auth_identities WHERE provider = $1 AND provider_uid = $2`, in.provider, in.providerUID).Scan(&userID)
	isNewUser := false

	if err != nil { // chưa có identity này
		if emailLower != "" {
			// Gộp vào user đã tồn tại cùng email (mọi provider), nếu có.
			_ = tx.QueryRow(ctx, `SELECT id FROM users WHERE email_lower = $1`, emailLower).Scan(&userID)
		}
		if userID == "" {
			isNewUser = true
			row := tx.QueryRow(ctx, `
				INSERT INTO users (email, email_lower, display_name, auth_providers)
				VALUES (NULLIF($1,''), NULLIF($2,''), NULLIF($3,''), '[]'::jsonb)
				RETURNING id`, in.email, emailLower, in.fullName)
			if err := row.Scan(&userID); err != nil {
				return nil, apperrors.ErrInternal
			}
			if _, err := tx.Exec(ctx, `INSERT INTO user_settings (user_id) VALUES ($1)`, userID); err != nil {
				return nil, apperrors.ErrInternal
			}
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO auth_identities (user_id, provider, provider_uid, email) VALUES ($1,$2,$3,NULLIF($4,''))
			ON CONFLICT (provider, provider_uid) DO UPDATE SET email = EXCLUDED.email`,
			userID, in.provider, in.providerUID, in.email); err != nil {
			return nil, apperrors.ErrInternal
		}
		if _, err := tx.Exec(ctx, `
			UPDATE users SET auth_providers = (
				SELECT jsonb_agg(DISTINCT p) FROM jsonb_array_elements_text(auth_providers || to_jsonb($2::text)) AS p
			) WHERE id = $1`, userID, in.provider); err != nil {
			return nil, apperrors.ErrInternal
		}
		// Apple chỉ gửi full_name/email ở lần đăng nhập ĐẦU — cập nhật nếu user hiện chưa có.
		if in.fullName != "" {
			_, _ = tx.Exec(ctx, `UPDATE users SET display_name = $2 WHERE id = $1 AND display_name IS NULL`, userID, in.fullName)
		}
	}

	var lockedAt *time.Time
	var status string
	if err := tx.QueryRow(ctx, `SELECT locked_at, status FROM users WHERE id = $1`, userID).Scan(&lockedAt, &status); err != nil {
		return nil, apperrors.ErrInternal
	}
	if lockedAt != nil {
		return nil, apperrors.New(403, "STAMPA_ACCOUNT_LOCKED", "Tài khoản này đã bị khoá. Liên hệ hỗ trợ để biết thêm.")
	}
	if status == "pending_delete" {
		// Đăng nhập lại trong 30 ngày = huỷ xoá (xem ghi chú đầu file).
		if _, err := tx.Exec(ctx, `UPDATE users SET status = 'active', delete_after = NULL WHERE id = $1`, userID); err != nil {
			return nil, apperrors.ErrInternal
		}
	}

	if in.deviceID != "" {
		if _, err := tx.Exec(ctx, `
			INSERT INTO devices (user_id, device_id, platform, last_seen_at) VALUES ($1,$2,NULLIF($3,''),NOW())
			ON CONFLICT (device_id) DO UPDATE SET user_id = EXCLUDED.user_id, platform = EXCLUDED.platform, last_seen_at = NOW()`,
			userID, in.deviceID, in.platform); err != nil {
			return nil, apperrors.ErrInternal
		}
	}

	accessToken, refreshToken, aerr := issueTokenPair(c, tx, app.AppSecret, userID, in.deviceID)
	if aerr != nil {
		return nil, aerr
	}

	user, aerr := loadPublicSelf(c, tx, userID)
	if aerr != nil {
		return nil, aerr
	}

	return map[string]interface{}{
		"access_token": accessToken, "access_expires_in": int(accessTokenTTL.Seconds()),
		"refresh_token": refreshToken, "refresh_expires_in": int(refreshTokenTTL.Seconds()),
		"is_new_user": isNewUser, "user": user,
	}, nil
}

func loadPublicSelf(c *fiber.Ctx, tx pgx.Tx, userID string) (map[string]interface{}, *apperrors.AppError) {
	var username, displayName, avatarURL, email *string
	var authProviders []byte
	var isPro bool
	var createdAt time.Time
	err := tx.QueryRow(c.Context(), `
		SELECT username, display_name, NULL, email, auth_providers, is_pro, created_at FROM users WHERE id = $1`, userID).
		Scan(&username, &displayName, &avatarURL, &email, &authProviders, &isPro, &createdAt)
	if err != nil {
		return nil, apperrors.ErrInternal
	}
	return map[string]interface{}{
		"user_id": userID, "username": username, "display_name": displayName, "avatar_url": avatarURL, "email": email,
		"auth_providers": rawJSONOrEmptyArray(authProviders), "is_pro": isPro, "created_at": createdAt,
	}, nil
}

// hashPassword/checkPassword: bcrypt chỉ nhận tối đa 72 byte đầu vào, trong khi giới hạn
// 8-64 KÝ TỰ ở RequestSchema cho phép mật khẩu có dấu (vd. tiếng Việt, UTF-8 nhiều byte/ký tự)
// vượt quá 72 byte — bcrypt.GenerateFromPassword sẽ lỗi "password length exceeds 72 bytes"
// thay vì tự cắt. Băm trước bằng SHA-256 (hex, luôn đúng 64 byte ASCII) rồi mới đưa vào bcrypt
// để giữ toàn bộ entropy của mật khẩu gốc mà không đụng giới hạn này.
func hashPassword(password string) (string, error) {
	sum := sha256.Sum256([]byte(password))
	hash, err := bcrypt.GenerateFromPassword([]byte(hex.EncodeToString(sum[:])), bcrypt.DefaultCost)
	return string(hash), err
}

func checkPassword(hash, password string) bool {
	if hash == "" {
		return false
	}
	sum := sha256.Sum256([]byte(password))
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(hex.EncodeToString(sum[:]))) == nil
}

const (
	loginFailLimit  = 5
	loginFailWindow = 15 * time.Minute
)

// checkLoginRateLimit/recordLoginFailure/resetLoginRateLimit: đếm số lần đăng nhập sai theo
// TÀI KHOẢN và theo IP (gateway.go:279 rollback transaction khi handler trả lỗi, nên bộ đếm
// không thể nằm trong transaction của chính request đang lỗi — ghi ngoài transaction bằng
// Redis, giống checkMFARateLimit ở kbookmark/mfa.go). Không có Redis cấu hình thì bỏ qua rate
// limit (không chặn đăng nhập vì thiếu hạ tầng phụ), cùng quy ước với checkTelemetryRateLimit.
func loginRateLimitKeys(c *fiber.Ctx, loginLower string) (acctKey, ipKey string) {
	return fmt.Sprintf("rl:stampaapp:login:acct:%s", loginLower), fmt.Sprintf("rl:stampaapp:login:ip:%s", c.IP())
}

func checkLoginRateLimit(c *fiber.Ctx, loginLower string) *apperrors.AppError {
	rdb := workspaces.Redis()
	if rdb == nil {
		return nil
	}
	acctKey, ipKey := loginRateLimitKeys(c, loginLower)
	for _, key := range []string{acctKey, ipKey} {
		count, err := rdb.Get(c.Context(), key).Int()
		if err == nil && count >= loginFailLimit {
			return apperrors.New(429, "STAMPA_LOGIN_LIMIT", "Bạn đã thử quá nhiều lần. Vui lòng thử lại sau.")
		}
	}
	return nil
}

func recordLoginFailure(c *fiber.Ctx, loginLower string) {
	rdb := workspaces.Redis()
	if rdb == nil {
		return
	}
	acctKey, ipKey := loginRateLimitKeys(c, loginLower)
	for _, key := range []string{acctKey, ipKey} {
		count, err := rdb.Incr(c.Context(), key).Result()
		if err == nil && count == 1 {
			rdb.Expire(c.Context(), key, loginFailWindow)
		}
	}
}

func resetLoginRateLimit(c *fiber.Ctx, loginLower string) {
	rdb := workspaces.Redis()
	if rdb == nil {
		return
	}
	acctKey, ipKey := loginRateLimitKeys(c, loginLower)
	rdb.Del(c.Context(), acctKey, ipKey)
}

func handleRegisterPassword(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	ctx := c.Context()
	username := strings.TrimSpace(stringField(body, "username"))
	usernameLower := lowerASCII(username)
	email := strings.TrimSpace(stringField(body, "email"))
	emailLower := strings.ToLower(email)
	password := stringField(body, "password")
	deviceID := stringField(body, "device_id")
	platform := stringField(body, "platform")

	if !usernameRegex.MatchString(usernameLower) {
		return nil, apperrors.New(422, "STAMPA_USERNAME_INVALID", "Username không hợp lệ.")
	}
	if !emailRegex.MatchString(emailLower) {
		return nil, apperrors.ErrInvalidParameters
	}

	var exists string
	if err := tx.QueryRow(ctx, `SELECT id FROM users WHERE username_lower = $1`, usernameLower).Scan(&exists); err == nil {
		return nil, apperrors.New(409, "STAMPA_USERNAME_TAKEN", "Username đã có người dùng.")
	}
	if err := tx.QueryRow(ctx, `SELECT id FROM users WHERE email_lower = $1`, emailLower).Scan(&exists); err == nil {
		// Đăng ký bằng email đã có tài khoản khác -> STAMPA_EMAIL_TAKEN, KHÔNG tự gắn mật khẩu
		// vào tài khoản đó (xem ghi chú kỹ thuật trong issue: khác với finishLogin, vốn CỐ Ý gộp
		// theo email cho Apple/Google/OTP vì các provider đó đã tự xác minh quyền sở hữu email;
		// đăng ký bằng mật khẩu thì chưa xác minh, nên không được gộp).
		return nil, apperrors.New(409, "STAMPA_EMAIL_TAKEN", "Email này đã được đăng ký.")
	}

	passwordHash, err := hashPassword(password)
	if err != nil {
		return nil, apperrors.ErrInternal
	}

	var userID string
	row := tx.QueryRow(ctx, `
		INSERT INTO users (username, username_lower, email, email_lower, password_hash, display_name, auth_providers)
		VALUES ($1,$2,$3,$4,$5,$1,'["password"]'::jsonb)
		RETURNING id`, username, usernameLower, email, emailLower, passwordHash)
	if err := row.Scan(&userID); err != nil {
		if workspaces.IsUniqueViolation(err) {
			return nil, apperrors.New(409, "STAMPA_USERNAME_TAKEN", "Username đã có người dùng.")
		}
		return nil, apperrors.ErrInternal
	}
	if _, err := tx.Exec(ctx, `INSERT INTO user_settings (user_id) VALUES ($1)`, userID); err != nil {
		return nil, apperrors.ErrInternal
	}
	// provider_uid dùng lại userID (cột VARCHAR) — truyền 2 tham số RIÊNG thay vì dùng lại $1 cho
	// cả cột UUID (user_id) lẫn cột VARCHAR (provider_uid): Postgres suy kiểu theo CỘT ĐẦU TIÊN
	// dùng tham số đó, dùng lại $1 ở đây gây lỗi "inconsistent types... uuid versus character
	// varying" (cùng dạng bug đã gặp và sửa ở FOLLOW_USER/notifications — xem social.go).
	if _, err := tx.Exec(ctx, `
		INSERT INTO auth_identities (user_id, provider, provider_uid, email) VALUES ($1,'password',$2,$3)`,
		userID, userID, email); err != nil {
		return nil, apperrors.ErrInternal
	}

	if deviceID != "" {
		if _, err := tx.Exec(ctx, `
			INSERT INTO devices (user_id, device_id, platform, last_seen_at) VALUES ($1,$2,NULLIF($3,''),NOW())
			ON CONFLICT (device_id) DO UPDATE SET user_id = EXCLUDED.user_id, platform = EXCLUDED.platform, last_seen_at = NOW()`,
			userID, deviceID, platform); err != nil {
			return nil, apperrors.ErrInternal
		}
	}

	accessToken, refreshToken, aerr := issueTokenPair(c, tx, app.AppSecret, userID, deviceID)
	if aerr != nil {
		return nil, aerr
	}
	user, aerr := loadPublicSelf(c, tx, userID)
	if aerr != nil {
		return nil, aerr
	}
	return map[string]interface{}{
		"access_token": accessToken, "access_expires_in": int(accessTokenTTL.Seconds()),
		"refresh_token": refreshToken, "refresh_expires_in": int(refreshTokenTTL.Seconds()),
		"is_new_user": true, "user": user,
	}, nil
}

func handleLoginPassword(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	ctx := c.Context()
	login := strings.TrimSpace(stringField(body, "login"))
	loginLower := strings.ToLower(login)
	password := stringField(body, "password")
	deviceID := stringField(body, "device_id")
	platform := stringField(body, "platform")

	if aerr := checkLoginRateLimit(c, loginLower); aerr != nil {
		return nil, aerr
	}

	var userID, passwordHash, status string
	var lockedAt *time.Time
	err := tx.QueryRow(ctx, `
		SELECT id, COALESCE(password_hash,''), status, locked_at FROM users
		WHERE username_lower = $1 OR email_lower = $1`, loginLower).
		Scan(&userID, &passwordHash, &status, &lockedAt)
	if err != nil || !checkPassword(passwordHash, password) {
		// Cùng 1 lỗi cho "không có tài khoản", "sai mật khẩu" lẫn "tài khoản chưa đặt mật khẩu
		// (chỉ đăng nhập Apple/Google/OTP)" — không để lộ trường hợp nào đang đúng.
		recordLoginFailure(c, loginLower)
		return nil, apperrors.New(401, "STAMPA_BAD_CREDENTIALS", "Sai tên đăng nhập hoặc mật khẩu.")
	}
	if lockedAt != nil {
		return nil, apperrors.New(403, "STAMPA_ACCOUNT_LOCKED", "Tài khoản này đã bị khoá. Liên hệ hỗ trợ để biết thêm.")
	}
	resetLoginRateLimit(c, loginLower)

	if status == "pending_delete" {
		// Đăng nhập lại trong 30 ngày = huỷ xoá, giống finishLogin.
		if _, err := tx.Exec(ctx, `UPDATE users SET status = 'active', delete_after = NULL WHERE id = $1`, userID); err != nil {
			return nil, apperrors.ErrInternal
		}
	}
	if deviceID != "" {
		if _, err := tx.Exec(ctx, `
			INSERT INTO devices (user_id, device_id, platform, last_seen_at) VALUES ($1,$2,NULLIF($3,''),NOW())
			ON CONFLICT (device_id) DO UPDATE SET user_id = EXCLUDED.user_id, platform = EXCLUDED.platform, last_seen_at = NOW()`,
			userID, deviceID, platform); err != nil {
			return nil, apperrors.ErrInternal
		}
	}

	accessToken, refreshToken, aerr := issueTokenPair(c, tx, app.AppSecret, userID, deviceID)
	if aerr != nil {
		return nil, aerr
	}
	user, aerr := loadPublicSelf(c, tx, userID)
	if aerr != nil {
		return nil, aerr
	}
	return map[string]interface{}{
		"access_token": accessToken, "access_expires_in": int(accessTokenTTL.Seconds()),
		"refresh_token": refreshToken, "refresh_expires_in": int(refreshTokenTTL.Seconds()),
		"is_new_user": false, "user": user,
	}, nil
}

func handleEmailRequestOTP(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	email := strings.ToLower(strings.TrimSpace(stringField(body, "email")))
	if !emailRegex.MatchString(email) {
		return nil, apperrors.ErrInvalidParameters
	}
	locale := localeFrom(c, body)
	ctx := c.Context()

	var lastCreated time.Time
	var countLastHour int
	_ = tx.QueryRow(ctx, `SELECT COALESCE(MAX(created_at), 'epoch') FROM otp_requests WHERE email = $1`, email).Scan(&lastCreated)
	_ = tx.QueryRow(ctx, `SELECT COUNT(*) FROM otp_requests WHERE email = $1 AND created_at > NOW() - INTERVAL '1 hour'`, email).Scan(&countLastHour)

	if !lastCreated.IsZero() && time.Since(lastCreated) < 60*time.Second {
		return nil, apperrors.New(429, "STAMPA_OTP_TOO_SOON", "Vui lòng đợi ít giây rồi gửi lại mã.")
	}
	if countLastHour >= 5 {
		return nil, apperrors.New(429, "STAMPA_OTP_LIMIT", "Bạn đã yêu cầu quá nhiều mã. Thử lại sau 1 giờ.")
	}

	code, err := randomDigits(6)
	if err != nil {
		return nil, apperrors.ErrInternal
	}
	codeHash := sha256Hex(code)
	if _, err := tx.Exec(ctx, `
		INSERT INTO otp_requests (email, code_hash, expires_at) VALUES ($1,$2,NOW() + INTERVAL '10 minutes')`,
		email, codeHash); err != nil {
		return nil, apperrors.ErrInternal
	}
	sendOTPEmail(email, code, locale)

	return map[string]interface{}{"otp_sent": true, "expires_in": 600, "resend_after": 60}, nil
}

func handleEmailVerifyOTP(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	email := strings.ToLower(strings.TrimSpace(stringField(body, "email")))
	otp := stringField(body, "otp")
	deviceID := stringField(body, "device_id")
	platform := stringField(body, "platform")
	ctx := c.Context()

	var id int64
	var codeHash string
	var attempts int
	var expiresAt time.Time
	err := tx.QueryRow(ctx, `
		SELECT id, code_hash, attempts, expires_at FROM otp_requests
		WHERE email = $1 AND used_at IS NULL ORDER BY created_at DESC LIMIT 1`, email).
		Scan(&id, &codeHash, &attempts, &expiresAt)
	if err != nil || time.Now().After(expiresAt) {
		return nil, apperrors.New(410, "STAMPA_OTP_EXPIRED", "Mã xác nhận đã hết hạn. Vui lòng gửi lại mã mới.")
	}

	if sha256Hex(otp) != codeHash {
		attempts++
		if attempts >= 5 {
			_, _ = tx.Exec(ctx, `UPDATE otp_requests SET attempts = $2, used_at = NOW() WHERE id = $1`, id, attempts)
			return nil, apperrors.New(410, "STAMPA_OTP_EXPIRED", "Mã xác nhận đã hết hạn. Vui lòng gửi lại mã mới.")
		}
		_, _ = tx.Exec(ctx, `UPDATE otp_requests SET attempts = $2 WHERE id = $1`, id, attempts)
		return nil, apperrors.New(400, "STAMPA_OTP_INVALID", "Mã xác nhận không đúng.")
	}
	if _, err := tx.Exec(ctx, `UPDATE otp_requests SET used_at = NOW() WHERE id = $1`, id); err != nil {
		return nil, apperrors.ErrInternal
	}

	return finishLogin(c, tx, app, finishLoginInput{
		provider: "email", providerUID: email, email: email, deviceID: deviceID, platform: platform,
	})
}

func handleRefreshToken(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	refreshToken := stringField(body, "refresh_token")
	deviceID := stringField(body, "device_id")
	ctx := c.Context()
	tokenHash := sha256Hex(refreshToken)

	var id, userID, tokenDeviceID string
	var revokedAt *time.Time
	var expiresAt time.Time
	err := tx.QueryRow(ctx, `
		SELECT id, user_id, device_id, revoked_at, expires_at FROM refresh_tokens WHERE token_hash = $1`, tokenHash).
		Scan(&id, &userID, &tokenDeviceID, &revokedAt, &expiresAt)
	if err != nil || tokenDeviceID != deviceID {
		return nil, apperrors.New(401, "STAMPA_REFRESH_INVALID", "Phiên đăng nhập đã hết hạn. Vui lòng đăng nhập lại.")
	}
	if revokedAt != nil {
		// Refresh token đã bị thu hồi nhưng vẫn bị dùng lại -> dấu hiệu bị đánh cắp: thu hồi
		// TOÀN BỘ phiên của thiết bị đó.
		_, _ = tx.Exec(ctx, `UPDATE refresh_tokens SET revoked_at = NOW() WHERE user_id = $1 AND device_id = $2 AND revoked_at IS NULL`, userID, deviceID)
		return nil, apperrors.New(401, "STAMPA_REFRESH_INVALID", "Phiên đăng nhập đã hết hạn. Vui lòng đăng nhập lại.")
	}
	if time.Now().After(expiresAt) {
		return nil, apperrors.New(401, "STAMPA_REFRESH_INVALID", "Phiên đăng nhập đã hết hạn. Vui lòng đăng nhập lại.")
	}

	if _, err := tx.Exec(ctx, `UPDATE refresh_tokens SET revoked_at = NOW() WHERE id = $1`, id); err != nil {
		return nil, apperrors.ErrInternal
	}
	accessToken, newRefresh, aerr := issueTokenPair(c, tx, app.AppSecret, userID, deviceID)
	if aerr != nil {
		return nil, aerr
	}
	return map[string]interface{}{
		"access_token": accessToken, "access_expires_in": int(accessTokenTTL.Seconds()),
		"refresh_token": newRefresh, "refresh_expires_in": int(refreshTokenTTL.Seconds()),
	}, nil
}

func handleLogout(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	userID := currentUserID(c)
	deviceID := stringField(body, "device_id")
	allDevices := boolFieldDefault(body, "all_devices", false)
	ctx := c.Context()

	if allDevices {
		if _, err := tx.Exec(ctx, `UPDATE refresh_tokens SET revoked_at = NOW() WHERE user_id = $1 AND revoked_at IS NULL`, userID); err != nil {
			return nil, apperrors.ErrInternal
		}
		if _, err := tx.Exec(ctx, `UPDATE devices SET push_token = NULL WHERE user_id = $1`, userID); err != nil {
			return nil, apperrors.ErrInternal
		}
	} else {
		if _, err := tx.Exec(ctx, `UPDATE refresh_tokens SET revoked_at = NOW() WHERE user_id = $1 AND device_id = $2 AND revoked_at IS NULL`, userID, deviceID); err != nil {
			return nil, apperrors.ErrInternal
		}
		if _, err := tx.Exec(ctx, `UPDATE devices SET push_token = NULL WHERE user_id = $1 AND device_id = $2`, userID, deviceID); err != nil {
			return nil, apperrors.ErrInternal
		}
	}
	return map[string]interface{}{"logged_out": true}, nil
}

func handleRequestDataExport(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	userID := currentUserID(c)
	format := stringField(body, "format")
	if format == "" {
		format = "zip_json"
	}
	ctx := c.Context()

	var existingStatus string
	var requestedAt time.Time
	err := tx.QueryRow(ctx, `SELECT status, requested_at FROM data_exports WHERE user_id = $1 ORDER BY requested_at DESC LIMIT 1`, userID).Scan(&existingStatus, &requestedAt)
	if err == nil {
		if existingStatus == "queued" || existingStatus == "processing" {
			return nil, apperrors.New(409, "STAMPA_EXPORT_IN_PROGRESS", "Yêu cầu xuất dữ liệu trước đó đang được xử lý.")
		}
		if time.Since(requestedAt) < 24*time.Hour {
			return nil, apperrors.New(429, "STAMPA_EXPORT_LIMIT", "Bạn chỉ có thể xuất dữ liệu 1 lần mỗi ngày.")
		}
	}

	var exportID string
	if err := tx.QueryRow(ctx, `
		INSERT INTO data_exports (user_id, format, status) VALUES ($1,$2,'queued') RETURNING id`,
		userID, format).Scan(&exportID); err != nil {
		return nil, apperrors.ErrInternal
	}
	return map[string]interface{}{"export_id": exportID, "status": "queued", "estimated_minutes": 10}, nil
}

func handleGetDataExportStatus(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	userID := currentUserID(c)
	var exportID, status string
	var storageKey *string
	var sizeBytes *int64
	var expiresAt *time.Time
	err := tx.QueryRow(c.Context(), `
		SELECT id, status, storage_key, size_bytes, expires_at FROM data_exports
		WHERE user_id = $1 ORDER BY requested_at DESC LIMIT 1`, userID).
		Scan(&exportID, &status, &storageKey, &sizeBytes, &expiresAt)
	if err != nil {
		return nil, apperrors.New(404, "STAMPA_EXPORT_NOT_FOUND", "Bạn chưa có yêu cầu xuất dữ liệu nào.")
	}
	resp := map[string]interface{}{"export_id": exportID, "status": status, "download_url": nil, "expires_at": expiresAt, "size_bytes": sizeBytes}
	if status == "ready" && storageKey != nil && workspaces.Storage() != nil {
		if set, err := workspaces.Storage().LoadTx(c.Context(), tx); err == nil {
			if url, err := storageSignGet(c, set, *storageKey); err == nil {
				resp["download_url"] = url
			}
		}
	}
	return resp, nil
}

func handleDeleteAccount(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	userID := currentUserID(c)
	confirmText := strings.ToUpper(strings.TrimSpace(stringField(body, "confirm_text")))
	if confirmText != "XOA" && confirmText != "DELETE" {
		return nil, apperrors.New(400, "STAMPA_DELETE_CONFIRM_MISMATCH", "Vui lòng nhập đúng chữ XOA để xác nhận.")
	}
	reason := stringField(body, "reason")
	deleteAfter := time.Now().Add(30 * 24 * time.Hour)
	if _, err := tx.Exec(c.Context(), `
		UPDATE users SET status = 'pending_delete', delete_after = $2, delete_reason = NULLIF($3,'') WHERE id = $1`,
		userID, deleteAfter, reason); err != nil {
		return nil, apperrors.ErrInternal
	}
	return map[string]interface{}{"status": "pending_delete", "delete_after": deleteAfter}, nil
}

// handleImportGuestData gộp dữ liệu "chế độ khách" vào tài khoản vừa đăng nhập — idempotent
// theo client_id (bảng guest_import_claims), "giữ ngày đóng dấu SỚM NHẤT nếu cùng 1 tỉnh"
// (ON CONFLICT ... LEAST). destination_slug không tồn tại trong danh mục bị bỏ qua êm (không
// chặn phần còn lại của gói dữ liệu) — xem ghi chú trong PR/báo cáo cuối: đây là một diễn giải
// thực dụng vì response schema của API này không có chỗ liệt kê "mục không hợp lệ".
func handleImportGuestData(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	if len(c.Body()) > 5*1024*1024 {
		return nil, apperrors.New(413, "STAMPA_IMPORT_TOO_LARGE", "Dữ liệu quá lớn để đồng bộ một lần. App sẽ tự chia nhỏ và thử lại.")
	}
	userID := currentUserID(c)
	ctx := c.Context()

	importedStamps, skippedStamps := importGuestStamps(ctx, tx, userID, bodyArray(body, "stamps"))
	importedTrips, skippedTrips := importGuestTrips(ctx, tx, userID, bodyArray(body, "trips"))
	importedCheckins, skippedCheckins := importGuestCheckins(ctx, tx, userID, bodyArray(body, "checkins"))
	importedWishlist, skippedWishlist := importGuestWishlist(ctx, tx, userID, bodyStringArray(body, "wishlist_place_ids"))

	var stampedCount, totalCount int
	_ = tx.QueryRow(ctx, `SELECT COUNT(*) FROM passport_stamps WHERE user_id = $1`, userID).Scan(&stampedCount)
	_ = tx.QueryRow(ctx, `SELECT COUNT(*) FROM destinations_catalog`).Scan(&totalCount)

	return map[string]interface{}{
		"imported":           map[string]interface{}{"stamps": importedStamps, "trips": importedTrips, "checkins": importedCheckins, "wishlist": importedWishlist},
		"skipped_duplicates": map[string]interface{}{"stamps": skippedStamps, "trips": skippedTrips, "checkins": skippedCheckins, "wishlist": skippedWishlist},
		"passport":           map[string]interface{}{"stamped_count": stampedCount, "total_count": totalCount},
	}, nil
}

func bodyArray(body map[string]interface{}, key string) []interface{} {
	arr, _ := body[key].([]interface{})
	return arr
}

func bodyStringArray(body map[string]interface{}, key string) []string {
	arr, _ := body[key].([]interface{})
	out := make([]string, 0, len(arr))
	for _, v := range arr {
		if s, ok := v.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

// claimGuestImport ghi nhận đã xử lý 1 client_id (chống gửi lại trùng khi app retry). TRƯỚC
// ĐÂY INSERT không có ON CONFLICT: khi client_id đã tồn tại, Postgres báo lỗi trùng khoá và
// HUỶ CẢ transaction đang mở (mọi câu lệnh sau + COMMIT đều fail theo), chứ không chỉ bỏ qua
// đúng 1 item trùng (issue #4 mục 4, nguyên nhân 1). ON CONFLICT DO NOTHING + kiểm tra
// RowsAffected() mới đúng là "item này đã claim trước đó -> false" mà không làm hỏng transaction.
func claimGuestImport(ctx context.Context, tx pgx.Tx, userID, kind, clientID string) bool {
	if clientID == "" {
		return true
	}
	tag, err := tx.Exec(ctx, `INSERT INTO guest_import_claims (user_id, kind, client_id) VALUES ($1,$2,$3) ON CONFLICT DO NOTHING`, userID, kind, clientID)
	return err == nil && tag.RowsAffected() > 0
}

func importGuestStamps(ctx context.Context, tx pgx.Tx, userID string, items []interface{}) (imported, skipped int) {
	for _, raw := range items {
		m, ok := raw.(map[string]interface{})
		if !ok {
			continue
		}
		clientID := stringField(m, "client_id")
		// destination_slug chỉ duy nhất TRONG 1 quốc gia (vd. nhiều nước cùng có tỉnh "Central") —
		// client phải gửi kèm "country" (nó đã có sẵn từ GET_DESTINATIONS lúc ghi dấu lúc offline),
		// không suy ngược country từ slug một mình được.
		slug := stringField(m, "destination_slug")
		country := upperASCII(stringField(m, "country"))
		var frame string
		if err := tx.QueryRow(ctx, `SELECT recommended_frame FROM destinations_catalog WHERE country = $1 AND slug = $2`, country, slug).Scan(&frame); err != nil {
			continue // (country, destination_slug) không tồn tại trong danh mục -> bỏ qua êm
		}
		// Chỉ claim client_id SAU KHI điểm đến đã hợp lệ (issue #4 mục 4, nguyên nhân 2) — nếu
		// claim trước, 1 điểm đến chưa có trong danh mục sẽ bị coi là "đã claim" vĩnh viễn và
		// lần gửi lại sau (khi danh mục đã có điểm đến đó) vẫn bị bỏ qua nhầm thành trùng.
		if !claimGuestImport(ctx, tx, userID, "stamp", clientID) {
			skipped++
			continue
		}
		stampedAt := parseTimeOrNow(stringField(m, "stamped_at"))
		// Giữ method "past_visit" nếu client gửi kèm (issue stamppaapp#5) — đây là dấu "Đã đi
		// trước đây" được ghi lúc dùng app ở chế độ khách, gộp lại vẫn phải giữ đúng loại thay
		// vì bị đổ chung vào 'guest_import'. Mọi giá trị khác (kể cả thiếu field) coi như
		// 'guest_import' như cũ — không nhận các method chỉ hợp lệ lúc đóng dấu trực tiếp
		// (gps_auto/manual_checkin/photo_import) qua đường gộp dữ liệu này.
		method := "guest_import"
		if stringField(m, "method") == "past_visit" {
			method = "past_visit"
		}
		// Không có toạ độ thì lưu NULL thay vì 0 — (0,0) lọt vào checkImplausibleSpeed làm dấu
		// GPS thật ngay sau đó có thể bị 403 nhầm (issue stamppaapp#5).
		var lat, lng *float64
		if v, ok := numberField(m, "lat"); ok {
			lat = &v
		}
		if v, ok := numberField(m, "lng"); ok {
			lng = &v
		}
		tag, err := tx.Exec(ctx, `
			INSERT INTO passport_stamps (user_id, destination_slug, country, stamped_at, method, frame, lat, lng, client_claim_id)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)
			ON CONFLICT (user_id, destination_slug, country) DO UPDATE SET stamped_at = LEAST(passport_stamps.stamped_at, EXCLUDED.stamped_at)`,
			userID, slug, country, stampedAt, method, frame, lat, lng, nullableString(clientID))
		if err == nil && tag.RowsAffected() > 0 {
			imported++
		}
	}
	return
}

func importGuestTrips(ctx context.Context, tx pgx.Tx, userID string, items []interface{}) (imported, skipped int) {
	for _, raw := range items {
		m, ok := raw.(map[string]interface{})
		if !ok {
			continue
		}
		clientID := stringField(m, "client_id")
		if !claimGuestImport(ctx, tx, userID, "trip", clientID) {
			skipped++
			continue
		}
		startedAt := parseTimeOrNow(stringField(m, "started_at"))
		endedAt := parseTimeOrNow(stringField(m, "ended_at"))
		distanceM, _ := numberField(m, "distance_m")
		durationS, _ := numberField(m, "duration_s")
		title := stringField(m, "title")
		if title == "" {
			title = "Hành trình " + startedAt.Format("02/01/2006")
		}
		routePreviewJSON, _ := json.Marshal(map[string]interface{}{"encoded": stringField(m, "polyline")})
		if _, err := tx.Exec(ctx, `
			INSERT INTO trips (user_id, client_trip_id, title, status, started_at, ended_at, distance_m, moving_seconds, route_preview)
			VALUES ($1,$2,$3,'finished',$4,$5,$6,$7,$8)
			ON CONFLICT (user_id, client_trip_id) DO NOTHING`,
			userID, clientID, title, startedAt, endedAt, int64(distanceM), int64(durationS), routePreviewJSON); err == nil {
			imported++
		}
	}
	return
}

func importGuestCheckins(ctx context.Context, tx pgx.Tx, userID string, items []interface{}) (imported, skipped int) {
	for _, raw := range items {
		m, ok := raw.(map[string]interface{})
		if !ok {
			continue
		}
		clientID := stringField(m, "client_id")
		if !claimGuestImport(ctx, tx, userID, "checkin", clientID) {
			skipped++
			continue
		}
		lat, _ := numberField(m, "lat")
		lng, _ := numberField(m, "lng")
		at := parseTimeOrNow(stringField(m, "at"))
		placeID := nullableString(stringField(m, "place_id"))
		if _, err := tx.Exec(ctx, `
			INSERT INTO trip_checkins (user_id, client_checkin_id, place_id, lat, lng, at)
			VALUES ($1,$2,$3,$4,$5,$6) ON CONFLICT (user_id, client_checkin_id) DO NOTHING`,
			userID, clientID, placeID, lat, lng, at); err == nil {
			imported++
		}
	}
	return
}

func importGuestWishlist(ctx context.Context, tx pgx.Tx, userID string, placeIDs []string) (imported, skipped int) {
	for _, placeID := range placeIDs {
		tag, err := tx.Exec(ctx, `
			INSERT INTO wishlist (user_id, target_type, target_id) VALUES ($1,'place',$2)
			ON CONFLICT DO NOTHING`, userID, placeID)
		if err == nil && tag.RowsAffected() > 0 {
			imported++
		} else {
			skipped++
		}
	}
	return
}

func parseTimeOrNow(s string) time.Time {
	if s == "" {
		return time.Now()
	}
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t
	}
	return time.Now()
}

func randomDigits(n int) (string, error) {
	hexStr, err := generateRandomHex(8)
	if err != nil {
		return "", err
	}
	digits := make([]byte, n)
	for i := 0; i < n; i++ {
		digits[i] = '0' + hexStr[i]%10
	}
	return string(digits), nil
}

// sendOTPEmail là điểm tích hợp tạm thời — xem ghi chú #2 đầu file: hệ thống chưa có dịch vụ
// gửi email thật nào, nên hiện chỉ log ra server để test thủ công trong DEV.
func sendOTPEmail(email, code, locale string) {
	log.Printf("[stampaapp] (DEV placeholder — chưa có email thật) OTP cho %s (%s): %s", email, locale, code)
}

func rawJSONOrEmptyArray(raw []byte) interface{} {
	if len(raw) == 0 {
		return []interface{}{}
	}
	return jsonRawToAny(raw)
}
