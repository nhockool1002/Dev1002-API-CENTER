package kapinotes

import (
	"errors"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/jackc/pgx/v5"

	apperrors "dev1002-api-center/core-api/internal/errors"
	"dev1002-api-center/core-api/internal/storage"
	"dev1002-api-center/core-api/internal/workspaces"
)

// maxBackupSizeBytes giới hạn dung lượng file .kapibackup chấp nhận cho mỗi lần
// SYNC_UPLOAD — 500MB. Vì request/response giờ truyền file nhị phân thuần (không base64),
// Fiber BodyLimit (cmd/server/main.go) + Nginx client_max_body_size trên VPS chỉ cần
// >= đúng con số này (không cần dư thêm ~33% như hồi còn base64).
const maxBackupSizeBytes = 500 * 1024 * 1024

func init() {
	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode:        appCode,
		EndpointCode:   "SYNC_DOWNLOAD",
		HTTPMethod:     "GET",
		RoutePath:      "/sync",
		Description:    "Tải về bản sao lưu dữ liệu ghi chú gần nhất (file nhị phân .kapibackup) của user hiện tại, nếu có.",
		AuthLevel:      "APP_SIGN_USER_JWT",
		RequireUserJWT: true,
		RawResponse:    true,
		Changelog: []workspaces.ChangelogEntry{
			{Version: "1.0.0", Date: "2026-11-28", Note: "Khởi tạo API tải bản sao lưu đồng bộ (JSON + base64)."},
			{Version: "2.0.0", Date: "2026-11-28", Note: "Đổi sang trả file nhị phân thuần (application/octet-stream) thay vì base64 trong JSON — bỏ trường has_data/backup_base64, dùng HTTP 204 khi chưa có dữ liệu và header X-Updated-At khi có."},
		},
		Handler: handleSyncDownload,
	})

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode:        appCode,
		EndpointCode:   "SYNC_UPLOAD",
		HTTPMethod:     "PUT",
		RoutePath:      "/sync",
		Description:    "Ghi đè toàn bộ bản sao lưu dữ liệu ghi chú (file .kapibackup) của user hiện tại lên R2 (1 user = 1 file).",
		AuthLevel:      "APP_SIGN_USER_JWT",
		RequireUserJWT: true,
		RawBody:        true,
		BusinessErrors: []workspaces.BusinessError{
			{Code: "KAPINOTES_SYNC_001", HTTPStatus: 422, Message: "Dữ liệu sao lưu không hợp lệ (body rỗng)."},
			{Code: "KAPINOTES_SYNC_002", HTTPStatus: 413, Message: "Dữ liệu ghi chú quá lớn để đồng bộ (tối đa 500MB)."},
		},
		SuccessSample: map[string]interface{}{
			"updated_at": "2026-11-28T10:05:00Z",
		},
		Changelog: []workspaces.ChangelogEntry{
			{Version: "1.0.0", Date: "2026-11-28", Note: "Khởi tạo API lưu/đồng bộ bản sao lưu (JSON + base64)."},
			{Version: "2.0.0", Date: "2026-11-28", Note: "Đổi Request Body sang file nhị phân thuần (application/octet-stream) thay vì {\"backup_base64\":...} — gửi thẳng nội dung file .kapibackup, không bọc JSON."},
		},
		Handler: handleSyncUpload,
	})
}

func backupObjectKey(userID string) string {
	return storage.AppFolderPrefix(appCode) + userID + ".kapibackup"
}

// handleSyncDownload tự ghi response (RawResponse=true): 200 + body nhị phân + header
// X-Updated-At khi có dữ liệu, hoặc 204 No Content (không body) khi user chưa từng đồng bộ
// — đây KHÔNG phải lỗi, chỉ là "chưa có gì để tải", đúng theo yêu cầu gốc của App.
func handleSyncDownload(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	userID, _ := c.Locals("user_id").(string)
	if userID == "" {
		return nil, apperrors.ErrUserTokenInvalid
	}

	set, err := workspaces.Storage().LoadTx(c.Context(), tx)
	if err != nil {
		return nil, apperrors.New(503, "STORAGE_NOT_CONFIGURED", "Hệ thống chưa cấu hình kết nối lưu trữ.")
	}

	data, lastModified, err := storage.GetObject(c.Context(), set, backupObjectKey(userID))
	if err != nil {
		if errors.Is(err, storage.ErrObjectNotFound) {
			c.Status(fiber.StatusNoContent)
			return nil, nil
		}
		return nil, apperrors.ErrInternal
	}

	c.Set(fiber.HeaderContentType, "application/octet-stream")
	c.Set("X-Updated-At", lastModified.UTC().Format(time.RFC3339))
	if err := c.Send(data); err != nil {
		return nil, apperrors.ErrInternal
	}
	return nil, nil
}

// handleSyncUpload nhận nguyên byte thô của file .kapibackup qua c.Body() (RawBody=true),
// không còn parse JSON/base64. Dung lượng đã được Fiber BodyLimit chặn ở ngưỡng cao hơn
// maxBackupSizeBytes, nên vẫn cần tự kiểm tra lại đúng ngưỡng nghiệp vụ 500MB ở đây.
func handleSyncUpload(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	userID, _ := c.Locals("user_id").(string)
	if userID == "" {
		return nil, apperrors.ErrUserTokenInvalid
	}

	data := c.Body()
	if len(data) == 0 {
		return nil, apperrors.New(422, "KAPINOTES_SYNC_001", "Dữ liệu sao lưu không hợp lệ (body rỗng).")
	}
	if len(data) > maxBackupSizeBytes {
		return nil, apperrors.New(413, "KAPINOTES_SYNC_002", "Dữ liệu ghi chú quá lớn để đồng bộ (tối đa 500MB).")
	}

	set, err := workspaces.Storage().LoadTx(c.Context(), tx)
	if err != nil {
		return nil, apperrors.New(503, "STORAGE_NOT_CONFIGURED", "Hệ thống chưa cấu hình kết nối lưu trữ.")
	}

	if err := storage.PutObject(c.Context(), set, backupObjectKey(userID), data); err != nil {
		return nil, apperrors.ErrInternal
	}

	return map[string]interface{}{
		"updated_at": time.Now().UTC().Format(time.RFC3339),
	}, nil
}
