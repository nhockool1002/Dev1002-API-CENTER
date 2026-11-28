package kapinotes

import (
	"encoding/base64"
	"errors"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/jackc/pgx/v5"

	apperrors "dev1002-api-center/core-api/internal/errors"
	"dev1002-api-center/core-api/internal/storage"
	"dev1002-api-center/core-api/internal/workspaces"
)

// maxBackupSizeBytes giới hạn dung lượng file .kapibackup GỐC (trước base64) chấp nhận
// cho mỗi lần SYNC_UPLOAD — 500MB. Nhớ: body base64 lớn hơn ~33% (500MB -> ~667MB), và
// Fiber BodyLimit (cmd/server/main.go) + Nginx client_max_body_size trên VPS phải >= đó.
const maxBackupSizeBytes = 500 * 1024 * 1024

func init() {
	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode:        appCode,
		EndpointCode:   "SYNC_DOWNLOAD",
		HTTPMethod:     "GET",
		RoutePath:      "/sync",
		Description:    "Tải về bản sao lưu dữ liệu ghi chú gần nhất của user hiện tại (nếu có) từ R2.",
		AuthLevel:      "APP_SIGN_USER_JWT",
		RequireUserJWT: true,
		SuccessSample: map[string]interface{}{
			"has_data":      true,
			"updated_at":    "2026-11-28T10:00:00Z",
			"backup_base64": "<base64 của file .kapibackup>",
		},
		Changelog: []workspaces.ChangelogEntry{
			{Version: "1.0.0", Date: "2026-11-28", Note: "Khởi tạo API tải bản sao lưu đồng bộ."},
		},
		Handler: handleSyncDownload,
	})

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode:        appCode,
		EndpointCode:   "SYNC_UPLOAD",
		HTTPMethod:     "PUT",
		RoutePath:      "/sync",
		Description:    "Ghi đè toàn bộ bản sao lưu dữ liệu ghi chú của user hiện tại lên R2 (1 user = 1 file).",
		AuthLevel:      "APP_SIGN_USER_JWT",
		RequireUserJWT: true,
		RequestSchema: []workspaces.ParamSpec{
			{Name: "backup_base64", In: "body", Type: "string", Required: true,
				Description: "Toàn bộ nội dung file .kapibackup (zip), encode base64. Tối đa 500MB dữ liệu gốc."},
		},
		SuccessSample: map[string]interface{}{
			"updated_at": "2026-11-28T10:05:00Z",
		},
		BusinessErrors: []workspaces.BusinessError{
			{Code: "KAPINOTES_SYNC_001", HTTPStatus: 422, Message: "Dữ liệu sao lưu không hợp lệ."},
			{Code: "KAPINOTES_SYNC_002", HTTPStatus: 413, Message: "Dữ liệu ghi chú quá lớn để đồng bộ."},
		},
		Changelog: []workspaces.ChangelogEntry{
			{Version: "1.0.0", Date: "2026-11-28", Note: "Khởi tạo API lưu/đồng bộ bản sao lưu."},
		},
		Handler: handleSyncUpload,
	})
}

func backupObjectKey(userID string) string {
	return storage.AppFolderPrefix(appCode) + userID + ".kapibackup"
}

func handleSyncDownload(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	userID, _ := c.Locals("user_id").(string)
	if userID == "" {
		return nil, apperrors.ErrUserTokenInvalid
	}

	set, err := workspaces.Storage().Load(c.Context())
	if err != nil {
		return nil, apperrors.New(503, "STORAGE_NOT_CONFIGURED", "Hệ thống chưa cấu hình kết nối lưu trữ.")
	}

	data, lastModified, err := storage.GetObject(c.Context(), set, backupObjectKey(userID))
	if err != nil {
		if errors.Is(err, storage.ErrObjectNotFound) {
			return map[string]interface{}{
				"has_data":      false,
				"updated_at":    nil,
				"backup_base64": nil,
			}, nil
		}
		return nil, apperrors.ErrInternal
	}

	return map[string]interface{}{
		"has_data":      true,
		"updated_at":    lastModified.UTC().Format(time.RFC3339),
		"backup_base64": base64.StdEncoding.EncodeToString(data),
	}, nil
}

func handleSyncUpload(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	userID, _ := c.Locals("user_id").(string)
	if userID == "" {
		return nil, apperrors.ErrUserTokenInvalid
	}

	encoded := stringField(body, "backup_base64")
	if encoded == "" {
		return nil, apperrors.New(422, "KAPINOTES_SYNC_001", "Dữ liệu sao lưu không hợp lệ.")
	}
	data, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return nil, apperrors.New(422, "KAPINOTES_SYNC_001", "Dữ liệu sao lưu không hợp lệ.")
	}
	if len(data) > maxBackupSizeBytes {
		return nil, apperrors.New(413, "KAPINOTES_SYNC_002", "Dữ liệu ghi chú quá lớn để đồng bộ.")
	}

	set, err := workspaces.Storage().Load(c.Context())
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
