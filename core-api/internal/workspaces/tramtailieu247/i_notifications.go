// Package tramtailieu247 (notifications.go) — Nhóm I: Thông báo (I1-I3).
package tramtailieu247

import (
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/jackc/pgx/v5"

	apperrors "dev1002-api-center/core-api/internal/errors"
	"dev1002-api-center/core-api/internal/workspaces"
)

// validNotificationEvents là danh sách event webhook/email hợp lệ cho I3, theo đúng Order
// Format: document_published, document_rejected, new_comment, import_batch_completed.
var validNotificationEvents = map[string]bool{
	"document_published": true, "document_rejected": true, "new_comment": true, "import_batch_completed": true,
}

func init() {
	workspaces.RegisterMigration(appCode, `
		CREATE TABLE IF NOT EXISTS notifications (
			id         UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			user_id    UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			type       VARCHAR(50) NOT NULL,
			message    TEXT NOT NULL,
			is_read    BOOLEAN NOT NULL DEFAULT false,
			created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
		);
		CREATE INDEX IF NOT EXISTS notifications_user_idx ON notifications (user_id, created_at DESC);

		CREATE TABLE IF NOT EXISTS notification_settings (
			id            SMALLINT PRIMARY KEY DEFAULT 1,
			webhook_url   VARCHAR(1000),
			notify_email  VARCHAR(255),
			events        TEXT[] NOT NULL DEFAULT '{}',
			updated_at    TIMESTAMPTZ NOT NULL DEFAULT NOW()
		);
	`)

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "LIST_MY_NOTIFICATIONS", HTTPMethod: "GET", RoutePath: "/users/me/notifications",
		Description: "Danh sách thông báo của tôi.", AuthLevel: "APP_SIGN_USER_JWT", RequireUserJWT: true,
		SuccessSample: map[string]interface{}{"items": []interface{}{map[string]interface{}{
			"id": "uuid", "type": "document_published", "message": `Tài liệu "Đề thi Toán 12" đã được xuất bản.`, "is_read": false, "created_at": "...",
		}}},
		Changelog: []workspaces.ChangelogEntry{{Version: "1.0.0", Date: "2026-12-02", Note: "Khởi tạo danh sách thông báo."}},
		Handler:   handleListMyNotifications,
	})

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "MARK_NOTIFICATION_READ", HTTPMethod: "PATCH", RoutePath: "/users/me/notifications/:id/read",
		Description: "Đánh dấu đã đọc 1 thông báo.", AuthLevel: "APP_SIGN_USER_JWT", RequireUserJWT: true,
		SuccessSample: map[string]interface{}{"id": "uuid", "is_read": true},
		Changelog:     []workspaces.ChangelogEntry{{Version: "1.0.0", Date: "2026-12-02", Note: "Khởi tạo đánh dấu đã đọc."}},
		Handler:       handleMarkNotificationRead,
	})

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "ADMIN_CONFIG_NOTIFICATION_WEBHOOK", HTTPMethod: "POST", RoutePath: "/admin/notifications/webhook-config",
		Description: "Khai báo webhook/email nhận event hệ thống.", AuthLevel: "APP_SIGN_USER_JWT", RequireUserJWT: true,
		RequestSchema: []workspaces.ParamSpec{
			{Name: "webhook_url", In: "body", Type: "string"},
			{Name: "notify_email", In: "body", Type: "string"},
			{Name: "events", In: "body", Type: "array", Required: true, Description: "string[] — document_published|document_rejected|new_comment|import_batch_completed"},
		},
		SuccessSample: map[string]interface{}{"saved": true},
		Changelog:     []workspaces.ChangelogEntry{{Version: "1.0.0", Date: "2026-12-02", Note: "Khởi tạo cấu hình webhook."}},
		Handler:       handleAdminConfigNotificationWebhook,
	})
}

// notifyUser tạo 1 thông báo in-app cho user (bỏ qua nếu userID nil — VD: tài liệu agent
// import chưa gắn uploader_id thật).
func notifyUser(c *fiber.Ctx, tx pgx.Tx, userID *string, notifType, message string) *apperrors.AppError {
	if userID == nil || *userID == "" {
		return nil
	}
	if _, err := tx.Exec(c.Context(), `INSERT INTO notifications (user_id, type, message) VALUES ($1,$2,$3)`,
		*userID, notifType, message); err != nil {
		return apperrors.ErrInternal
	}
	return nil
}

func handleListMyNotifications(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	userID := currentUserID(c)
	rows, err := tx.Query(c.Context(), `
		SELECT id, type, message, is_read, created_at FROM notifications
		WHERE user_id = $1 ORDER BY created_at DESC LIMIT 100`, userID)
	if err != nil {
		return nil, apperrors.ErrInternal
	}
	defer rows.Close()

	items := []map[string]interface{}{}
	for rows.Next() {
		var id, typ, message string
		var isRead bool
		var createdAt time.Time
		if err := rows.Scan(&id, &typ, &message, &isRead, &createdAt); err != nil {
			return nil, apperrors.ErrInternal
		}
		items = append(items, map[string]interface{}{
			"id": id, "type": typ, "message": message, "is_read": isRead, "created_at": createdAt,
		})
	}
	return map[string]interface{}{"items": items}, nil
}

func handleMarkNotificationRead(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	userID := currentUserID(c)
	id := workspaces.PathParam(c, "id")
	tag, err := tx.Exec(c.Context(), `UPDATE notifications SET is_read = true WHERE id = $1 AND user_id = $2`, id, userID)
	if err != nil {
		return nil, apperrors.ErrInternal
	}
	if tag.RowsAffected() == 0 {
		return nil, apperrors.ErrNotFound
	}
	return map[string]interface{}{"id": id, "is_read": true}, nil
}

func handleAdminConfigNotificationWebhook(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	if aerr := requireUserRole(c, tx, currentUserID(c), roleAdmin); aerr != nil {
		return nil, aerr
	}
	events := stringSliceField(body, "events")
	for _, e := range events {
		if !validNotificationEvents[e] {
			return nil, apperrors.New(422, "VAL_INVALID_PARAMETERS", "events chứa giá trị không hợp lệ: "+e)
		}
	}

	if _, err := tx.Exec(c.Context(), `
		INSERT INTO notification_settings (id, webhook_url, notify_email, events)
		VALUES (1, NULLIF($1,''), NULLIF($2,''), $3)
		ON CONFLICT (id) DO UPDATE SET
			webhook_url = NULLIF($1,''), notify_email = NULLIF($2,''), events = $3, updated_at = NOW()`,
		stringField(body, "webhook_url"), stringField(body, "notify_email"), events); err != nil {
		return nil, apperrors.ErrInternal
	}
	return map[string]interface{}{"saved": true}, nil
}
