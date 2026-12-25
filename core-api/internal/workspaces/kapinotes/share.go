// share.go — SHARE_UPLOAD: nhận file PDF (đã xuất sẵn trên máy từ 1 ghi chú) dạng nhị
// phân thuần, lưu vĩnh viễn vào vùng công khai-đọc của R2 (storage.PublicBaseURL), tạo
// 1 bản ghi chia sẻ MỚI mỗi lần gọi (không ghi đè, khác SYNC_UPLOAD) và trả về URL xem-only
// công khai, không cần đăng nhập khi mở.
package kapinotes

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"strings"

	"github.com/gofiber/fiber/v2"
	"github.com/jackc/pgx/v5"

	apperrors "dev1002-api-center/core-api/internal/errors"
	"dev1002-api-center/core-api/internal/storage"
	"dev1002-api-center/core-api/internal/workspaces"
)

// maxShareSizeBytes giới hạn dung lượng PDF cho 1 lần chia sẻ — nhỏ hơn hẳn
// maxBackupSizeBytes (500MB, toàn bộ vault) vì đây chỉ là PDF xuất từ 1 ghi chú.
const maxShareSizeBytes = 20 * 1024 * 1024

func init() {
	workspaces.RegisterMigration(appCode, `
		CREATE TABLE IF NOT EXISTS shared_notes (
			id          VARCHAR(32) PRIMARY KEY,
			user_id     UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			object_key  TEXT NOT NULL,
			size_bytes  BIGINT NOT NULL,
			created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
		);
		CREATE INDEX IF NOT EXISTS shared_notes_user_id_idx ON shared_notes (user_id);
	`)

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode:        appCode,
		EndpointCode:   "SHARE_UPLOAD",
		HTTPMethod:     "POST",
		RoutePath:      "/share",
		Description:    "Nhận file PDF đã xuất từ 1 ghi chú, lưu công khai-đọc trên R2, tạo 1 link chia sẻ xem-only mới (không ghi đè link cũ).",
		AuthLevel:      "APP_SIGN_USER_JWT",
		RequireUserJWT: true,
		RawBody:        true,
		BusinessErrors: []workspaces.BusinessError{
			{Code: "KAPINOTES_SHARE_001", HTTPStatus: 422, Message: "File ghi chú không hợp lệ, thử lại."},
			{Code: "KAPINOTES_SHARE_002", HTTPStatus: 413, Message: "Ghi chú quá lớn để chia sẻ."},
		},
		SuccessSample: map[string]interface{}{
			"id":  "a1b2c3d4e5f6a7b8c9d0e1f2a3b4c5d6",
			"url": "https://files.example.com/kapinotes/shared/a1b2c3d4e5f6a7b8c9d0e1f2a3b4c5d6.pdf",
		},
		Changelog: []workspaces.ChangelogEntry{
			{Version: "1.0.0", Date: "2026-12-02", Note: "Khởi tạo API chia sẻ link xem-only cho ghi chú (thay thế cơ chế cũ qua Cloudflare Worker + Google ID token)."},
		},
		Handler: handleShareUpload,
	})
}

func shareObjectKey(id string) string {
	return storage.AppFolderPrefix(appCode) + "shared/" + id + ".pdf"
}

func generateShareID() (string, error) {
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}

func handleShareUpload(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	userID, _ := c.Locals("user_id").(string)
	if userID == "" {
		return nil, apperrors.ErrUserTokenInvalid
	}

	data := c.Body()
	if len(data) < 5 || string(data[:5]) != "%PDF-" {
		return nil, apperrors.New(422, "KAPINOTES_SHARE_001", "File ghi chú không hợp lệ, thử lại.")
	}
	if len(data) > maxShareSizeBytes {
		return nil, apperrors.New(413, "KAPINOTES_SHARE_002", "Ghi chú quá lớn để chia sẻ.")
	}

	set, err := workspaces.Storage().LoadTx(c.Context(), tx)
	if err != nil {
		return nil, apperrors.New(503, "STORAGE_NOT_CONFIGURED", "Hệ thống chưa cấu hình kết nối lưu trữ.")
	}
	if !strings.HasPrefix(set.PublicBaseURL, "http://") && !strings.HasPrefix(set.PublicBaseURL, "https://") {
		return nil, apperrors.New(503, "STORAGE_NOT_CONFIGURED", "Hệ thống chưa cấu hình domain công khai hợp lệ cho lưu trữ.")
	}

	id, err := generateShareID()
	if err != nil {
		return nil, apperrors.ErrInternal
	}
	key := shareObjectKey(id)

	if err := storage.PutObject(c.Context(), set, key, data); err != nil {
		return nil, apperrors.ErrInternal
	}

	if _, err := tx.Exec(c.Context(),
		`INSERT INTO shared_notes (id, user_id, object_key, size_bytes) VALUES ($1,$2,$3,$4)`,
		id, userID, key, len(data)); err != nil {
		return nil, apperrors.ErrInternal
	}

	url := fmt.Sprintf("%s/%s", strings.TrimRight(set.PublicBaseURL, "/"), key)

	return map[string]interface{}{
		"id":  id,
		"url": url,
	}, nil
}
