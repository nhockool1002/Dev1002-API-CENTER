// Package motobrawl (profile.go) — Nhóm Tài khoản đợt 2: UPDATE_PROFILE, DELETE_ACCOUNT
// (22-23 trong motobrawl_api_orders_batch2.md).
package motobrawl

import (
	"strings"

	"github.com/gofiber/fiber/v2"
	"github.com/jackc/pgx/v5"
	"golang.org/x/crypto/bcrypt"

	apperrors "dev1002-api-center/core-api/internal/errors"
	"dev1002-api-center/core-api/internal/workspaces"
)

// bannedDisplayNameWords là DANH SÁCH MẪU (placeholder) — đội game sẽ gửi bộ lọc thật
// (giống calcCoinsEarned ở races.go, dễ thay vì chỉ cần sửa hàm containsBannedWord).
var bannedDisplayNameWords = []string{"admin", "mod", "gm"}

func containsBannedWord(displayName string) bool {
	lower := strings.ToLower(displayName)
	for _, w := range bannedDisplayNameWords {
		if strings.Contains(lower, w) {
			return true
		}
	}
	return false
}

func init() {
	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "UPDATE_PROFILE", HTTPMethod: "PATCH", RoutePath: "/profile",
		Description: "Đổi tên hiển thị hoặc email. Chỉ gửi trường nào muốn đổi.",
		AuthLevel:   "APP_SIGN_USER_JWT", RequireUserJWT: true,
		RequestSchema: []workspaces.ParamSpec{
			{Name: "display_name", In: "body", Type: "string", MinLength: 1, MaxLength: 24},
			{Name: "email", In: "body", Type: "string", MaxLength: 120},
		},
		SuccessSample: map[string]interface{}{
			"id": "uuid", "username": "kang", "email": "kang@example.com", "display_name": "Kang", "created_at": "2026-12-04T16:00:00Z",
		},
		BusinessErrors: []workspaces.BusinessError{
			{Code: "MOTO_PROFILE_EMAIL_TAKEN", HTTPStatus: 409, Message: "Email này đã được đăng ký."},
			{Code: "MOTO_PROFILE_DISPLAY_NAME_INVALID", HTTPStatus: 422, Message: "Tên hiển thị không hợp lệ."},
		},
		Changelog: []workspaces.ChangelogEntry{{Version: "1.0.0", Date: "2026-12-05", Note: "Khởi tạo đổi hồ sơ."}},
		Handler:   handleUpdateProfile,
	})

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "DELETE_ACCOUNT", HTTPMethod: "DELETE", RoutePath: "/profile",
		Description: "Người chơi tự xoá tài khoản (ẩn danh hoá) sau khi xác nhận lại mật khẩu. Huỷ mọi phiên đăng nhập.",
		AuthLevel:   "APP_SIGN_USER_JWT", RequireUserJWT: true,
		RequestSchema: []workspaces.ParamSpec{
			{Name: "password", In: "body", Type: "string", Required: true, MinLength: 6, MaxLength: 64},
		},
		SuccessSample: map[string]interface{}{"deleted": true},
		BusinessErrors: []workspaces.BusinessError{
			{Code: "MOTO_PROFILE_WRONG_PASSWORD", HTTPStatus: 400, Message: "Mật khẩu không đúng."},
		},
		Changelog: []workspaces.ChangelogEntry{{Version: "1.0.0", Date: "2026-12-05", Note: "Khởi tạo tự xoá tài khoản."}},
		Handler:   handleDeleteAccount,
	})
}

func handleUpdateProfile(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	userID := currentUserID(c)
	displayNameRaw, hasDisplayName := body["display_name"].(string)
	emailRaw, hasEmail := body["email"].(string)
	if !hasDisplayName && !hasEmail {
		return nil, apperrors.New(422, "VAL_INVALID_PARAMETERS", "Phải gửi ít nhất một trường.")
	}

	if hasDisplayName {
		displayName := strings.TrimSpace(displayNameRaw)
		if displayName == "" || len(displayName) > 24 || containsBannedWord(displayName) {
			return nil, apperrors.New(422, "MOTO_PROFILE_DISPLAY_NAME_INVALID", "Tên hiển thị không hợp lệ.")
		}
		if _, err := tx.Exec(c.Context(), `UPDATE users SET display_name = $1, updated_at = NOW() WHERE id = $2`, displayName, userID); err != nil {
			return nil, apperrors.ErrInternal
		}
	}

	if hasEmail {
		email := strings.TrimSpace(emailRaw)
		emailLower := strings.ToLower(email)
		if !emailRegex.MatchString(email) || len(email) > 120 {
			return nil, apperrors.New(422, "VAL_INVALID_PARAMETERS", "Email không đúng định dạng.")
		}
		var exists bool
		if err := tx.QueryRow(c.Context(), `SELECT EXISTS(SELECT 1 FROM users WHERE email_lower = $1 AND id != $2)`, emailLower, userID).Scan(&exists); err != nil {
			return nil, apperrors.ErrInternal
		}
		if exists {
			return nil, apperrors.New(409, "MOTO_PROFILE_EMAIL_TAKEN", "Email này đã được đăng ký.")
		}
		if _, err := tx.Exec(c.Context(), `UPDATE users SET email = $1, email_lower = $2, updated_at = NOW() WHERE id = $3`, email, emailLower, userID); err != nil {
			if workspaces.IsUniqueViolation(err) {
				return nil, apperrors.New(409, "MOTO_PROFILE_EMAIL_TAKEN", "Email này đã được đăng ký.")
			}
			return nil, apperrors.ErrInternal
		}
	}

	var u userRecord
	row := tx.QueryRow(c.Context(), `SELECT id, COALESCE(username,''), COALESCE(email,''), COALESCE(display_name,''), created_at FROM users WHERE id = $1`, userID)
	if err := row.Scan(&u.id, &u.username, &u.email, &u.displayName, &u.createdAt); err != nil {
		return nil, apperrors.ErrInternal
	}
	return u.toJSON(), nil
}

// handleDeleteAccount ẩn danh hoá thay vì xoá cứng (giữ sổ giao dịch xu để đối soát, theo đúng
// ghi chú mục 6 Order Format #23): đổi username/email thành giá trị ẩn danh duy nhất (không thể
// đăng nhập lại), đặt deleted_at, khoá tài khoản (tái dùng locked_at — IsUserLocked sẽ tự chặn
// JWT cũ ngay từ request kế tiếp), huỷ mọi refresh token. Dữ liệu con (kho đồ/ví/tiến trình/kết
// quả đua/thư) được giữ nguyên dạng cũ gắn với user_id, không xoá, vì chúng đã mất ý nghĩa định
// danh một khi users.username/email đã ẩn danh hoá.
func handleDeleteAccount(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	userID := currentUserID(c)
	password := stringField(body, "password")

	var hash string
	if err := tx.QueryRow(c.Context(), `SELECT COALESCE(password_hash,'') FROM users WHERE id = $1`, userID).Scan(&hash); err != nil {
		return nil, apperrors.ErrInternal
	}
	if hash == "" || bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) != nil {
		return nil, apperrors.New(400, "MOTO_PROFILE_WRONG_PASSWORD", "Mật khẩu không đúng.")
	}

	anonUsername := "deleted_" + userID[:8]
	if _, err := tx.Exec(c.Context(), `
		UPDATE users SET
			username = $1, username_lower = $1, email = NULL, email_lower = NULL,
			display_name = 'Người chơi đã xoá', deleted_at = NOW(),
			locked_at = NOW(), locked_reason = 'self_deleted', locked_by = 'self',
			updated_at = NOW()
		WHERE id = $2`, anonUsername, userID); err != nil {
		return nil, apperrors.ErrInternal
	}
	if _, err := tx.Exec(c.Context(), `UPDATE refresh_tokens SET revoked_at = NOW() WHERE user_id = $1 AND revoked_at IS NULL`, userID); err != nil {
		return nil, apperrors.ErrInternal
	}
	// telemetry_events.user_id dùng ON DELETE SET NULL (xem routes.go) nhưng KHÔNG tự chạy ở đây
	// vì hàm này ẩn danh hoá (không xoá cứng users) — tự null hoá theo đúng mục 2 của TRACK_EVENTS
	// (#58 batch4): "Khi người chơi xoá tài khoản: xoá user_id khỏi các sự kiện của họ".
	if _, err := tx.Exec(c.Context(), `UPDATE telemetry_events SET user_id = NULL WHERE user_id = $1`, userID); err != nil {
		return nil, apperrors.ErrInternal
	}

	return map[string]interface{}{"deleted": true}, nil
}
