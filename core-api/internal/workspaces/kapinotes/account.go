// account.go — ACCOUNT_DELETE: cho phép user tự xoá vĩnh viễn (hard delete) tài khoản của
// chính mình sau khi xác nhận lại mật khẩu — Google Play yêu cầu mọi app cho tạo tài khoản
// phải có cách xoá tài khoản ngay trong app (trước đây chỉ có link web gửi yêu cầu qua email,
// xử lý tay — xem delete-account.html + cmd/kapinotes_account_delete làm phương án tạm/thay thế).
//
// hardDeleteAccountData là ĐƯỜNG XOÁ DUY NHẤT dùng chung bởi Handler này và
// cmd/kapinotes_account_delete, để tránh 2 nơi lệch logic xoá dữ liệu thật (storage + DB).
package kapinotes

import (
	"context"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/jackc/pgx/v5"
	"golang.org/x/crypto/bcrypt"

	apperrors "dev1002-api-center/core-api/internal/errors"
	"dev1002-api-center/core-api/internal/storage"
	"dev1002-api-center/core-api/internal/workspaces"
)

func init() {
	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode:        appCode,
		EndpointCode:   "ACCOUNT_DELETE",
		HTTPMethod:     "DELETE",
		RoutePath:      "/account",
		Description:    "Xoá vĩnh viễn tài khoản hiện tại sau khi xác nhận lại mật khẩu: bản ghi tài khoản, file sao lưu đồng bộ trên R2, mọi file PDF đã chia sẻ (link chia sẻ ngừng hoạt động), và vô hiệu hoá mọi access_token còn hạn.",
		AuthLevel:      "APP_SIGN_USER_JWT",
		RequireUserJWT: true,
		RequestSchema: []workspaces.ParamSpec{
			{Name: "password", In: "body", Type: "string", Required: true, Description: "Mật khẩu hiện tại, để xác nhận chính chủ trước khi xoá."},
		},
		SuccessSample: map[string]interface{}{
			"deleted":    true,
			"deleted_at": "2026-12-09T10:05:00Z",
		},
		BusinessErrors: []workspaces.BusinessError{
			{Code: "KAPINOTES_ACCOUNT_001", HTTPStatus: 401, Message: "Mật khẩu không đúng."},
		},
		Changelog: []workspaces.ChangelogEntry{
			{Version: "1.0.0", Date: "2026-12-09", Note: "Khởi tạo API tự xoá tài khoản trong app (yêu cầu Google Play), thay thế dần quy trình xoá tay qua email."},
		},
		Handler: handleAccountDelete,
	})
}

func handleAccountDelete(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	userID, _ := c.Locals("user_id").(string)
	if userID == "" {
		return nil, apperrors.ErrUserTokenInvalid
	}
	password := stringField(body, "password")

	var hash string
	row := tx.QueryRow(c.Context(), `SELECT password_hash FROM users WHERE id = $1`, userID)
	if err := row.Scan(&hash); err != nil {
		return nil, apperrors.ErrInternal
	}
	if bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) != nil {
		return nil, apperrors.New(401, "KAPINOTES_ACCOUNT_001", "Mật khẩu không đúng.")
	}

	set, err := workspaces.Storage().LoadTx(c.Context(), tx)
	if err != nil {
		return nil, apperrors.New(503, "STORAGE_NOT_CONFIGURED", "Hệ thống chưa cấu hình kết nối lưu trữ.")
	}

	if err := HardDeleteAccountData(c.Context(), tx, set, userID); err != nil {
		return nil, apperrors.ErrInternal
	}

	return map[string]interface{}{
		"deleted":    true,
		"deleted_at": time.Now().UTC().Format(time.RFC3339),
	}, nil
}

// HardDeleteAccountData xoá object trên R2 (file sao lưu SYNC_UPLOAD/SYNC_DOWNLOAD + mọi PDF
// SHARE_UPLOAD của user) rồi xoá bản ghi users — CASCADE (FK ON DELETE CASCADE) tự xoá kèm
// các dòng devices/shared_notes của user trong cùng transaction. Xoá object R2 TRƯỚC khi xoá
// DB: nếu storage.DeleteObject lỗi, transaction rollback và user có thể thử lại — tránh để
// sót bản ghi DB đã xoá nhưng file R2 vẫn còn (hoặc ngược lại).
//
// shared_notes.user_id đã có sẵn quan hệ user<->file ngay từ SHARE_UPLOAD (xem share.go) nên
// không có file PDF "mồ côi" nào cần xử lý riêng cho dữ liệu cũ.
//
// Exported để dùng chung với cmd/kapinotes_account_delete (xoá tay 1 tài khoản — stand-in
// cho API này, dùng khi yêu cầu xoá đến qua email trước khi app có ACCOUNT_DELETE, hoặc để
// admin xử lý ngay nếu client/API gặp trục trặc) — CHỈ một nơi hiện thực thao tác xoá thật.
func HardDeleteAccountData(ctx context.Context, tx pgx.Tx, set *storage.Settings, userID string) error {
	rows, err := tx.Query(ctx, `SELECT object_key FROM shared_notes WHERE user_id = $1`, userID)
	if err != nil {
		return err
	}
	var shareKeys []string
	for rows.Next() {
		var key string
		if scanErr := rows.Scan(&key); scanErr != nil {
			rows.Close()
			return scanErr
		}
		shareKeys = append(shareKeys, key)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}

	// DeleteObject coi key không tồn tại là thành công (idempotent) — user chưa từng
	// SYNC_UPLOAD vẫn xoá tài khoản bình thường, không có file sao lưu để xoá.
	if err := storage.DeleteObject(ctx, set, backupObjectKey(userID)); err != nil {
		return err
	}
	for _, key := range shareKeys {
		if err := storage.DeleteObject(ctx, set, key); err != nil {
			return err
		}
	}

	if _, err := tx.Exec(ctx, `DELETE FROM users WHERE id = $1`, userID); err != nil {
		return err
	}
	return nil
}
