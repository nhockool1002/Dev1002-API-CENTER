// Package tramtailieu247 (moderation.go) — Nhóm E: Kiểm duyệt tài liệu (E1-E4).
package tramtailieu247

import (
	"fmt"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/jackc/pgx/v5"

	apperrors "dev1002-api-center/core-api/internal/errors"
	"dev1002-api-center/core-api/internal/workspaces"
)

func init() {
	workspaces.RegisterMigration(appCode, `
		CREATE TABLE IF NOT EXISTS document_moderation_log (
			id            UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			document_id   UUID NOT NULL REFERENCES documents(id) ON DELETE CASCADE,
			step          VARCHAR(20) NOT NULL,
			decision      VARCHAR(20) NOT NULL,
			reject_reason TEXT,
			by_user_id    UUID REFERENCES users(id),
			created_at    TIMESTAMPTZ NOT NULL DEFAULT NOW()
		);
		CREATE INDEX IF NOT EXISTS document_moderation_log_doc_idx ON document_moderation_log (document_id);
	`)

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "LIST_MODERATION_QUEUE_DOCUMENTS", HTTPMethod: "GET", RoutePath: "/moderation/documents",
		Description: "Hàng đợi kiểm duyệt tài liệu cho editor/admin.", AuthLevel: "APP_SIGN_USER_JWT", RequireUserJWT: true,
		SuccessSample: map[string]interface{}{"items": []interface{}{map[string]interface{}{
			"id": "uuid", "title": "...", "status": "pending_editor", "uploader_id": "uuid", "source": "agent_import", "copyright_risk": "low",
		}}},
		Changelog: []workspaces.ChangelogEntry{{Version: "1.0.0", Date: "2026-12-02", Note: "Khởi tạo hàng đợi kiểm duyệt."}},
		Handler:   handleListModerationQueueDocuments,
	})

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "EDITOR_REVIEW_DOCUMENT", HTTPMethod: "PATCH", RoutePath: "/moderation/documents/:id/editor-review",
		Description: "Editor duyệt/từ chối tài liệu ở bước 1.", AuthLevel: "APP_SIGN_USER_JWT", RequireUserJWT: true,
		RequestSchema: []workspaces.ParamSpec{
			{Name: "decision", In: "body", Type: "string", Required: true, Enum: []string{"approve", "reject"}},
			{Name: "reject_reason", In: "body", Type: "string"},
		},
		SuccessSample: map[string]interface{}{"id": "uuid", "status": "pending_admin"},
		Changelog:     []workspaces.ChangelogEntry{{Version: "1.0.0", Date: "2026-12-02", Note: "Khởi tạo duyệt editor."}},
		Handler:       handleEditorReviewDocument,
	})

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "ADMIN_REVIEW_DOCUMENT", HTTPMethod: "PATCH", RoutePath: "/moderation/documents/:id/admin-review",
		Description: "Admin duyệt/từ chối tài liệu ở bước 2 (publish).", AuthLevel: "APP_SIGN_USER_JWT", RequireUserJWT: true,
		RequestSchema: []workspaces.ParamSpec{
			{Name: "decision", In: "body", Type: "string", Required: true, Enum: []string{"publish", "reject"}},
			{Name: "reject_reason", In: "body", Type: "string"},
		},
		SuccessSample: map[string]interface{}{"id": "uuid", "status": "published", "published_at": "..."},
		Changelog:     []workspaces.ChangelogEntry{{Version: "1.0.0", Date: "2026-12-02", Note: "Khởi tạo duyệt admin."}},
		Handler:       handleAdminReviewDocument,
	})

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "GET_DOCUMENT_MODERATION_LOG", HTTPMethod: "GET", RoutePath: "/documents/:id/moderation-log",
		Description: "Lịch sử kiểm duyệt của 1 tài liệu.", AuthLevel: "APP_SIGN_USER_JWT", RequireUserJWT: true,
		SuccessSample: map[string]interface{}{"items": []interface{}{map[string]interface{}{
			"step": "editor_review", "decision": "approve", "by": "uuid", "at": "...",
		}}},
		Changelog: []workspaces.ChangelogEntry{{Version: "1.0.0", Date: "2026-12-02", Note: "Khởi tạo lịch sử kiểm duyệt."}},
		Handler:   handleGetDocumentModerationLog,
	})
}

func handleListModerationQueueDocuments(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	if _, aerr := requireMinRole(c, tx, currentUserID(c), roleEditor); aerr != nil {
		return nil, aerr
	}
	status := c.Query("status")
	if status != docStatusPendingEditor && status != docStatusPendingAdmin {
		return nil, apperrors.New(422, "VAL_INVALID_PARAMETERS", "status phải là pending_editor hoặc pending_admin.")
	}
	sourceFilter := c.Query("source")

	rows, err := tx.Query(c.Context(), `
		SELECT id, title, status, uploader_id, source, COALESCE(copyright_risk,'')
		FROM documents WHERE status = $1 AND ($2 = '' OR source = $2)
		ORDER BY created_at ASC`, status, sourceFilter)
	if err != nil {
		return nil, apperrors.ErrInternal
	}
	defer rows.Close()

	items := []map[string]interface{}{}
	for rows.Next() {
		var id, title, st, source, risk string
		var uploader *string
		if err := rows.Scan(&id, &title, &st, &uploader, &source, &risk); err != nil {
			return nil, apperrors.ErrInternal
		}
		items = append(items, map[string]interface{}{
			"id": id, "title": title, "status": st, "uploader_id": strOrNil(uploader),
			"source": source, "copyright_risk": nullableString(risk),
		})
	}
	return map[string]interface{}{"items": items}, nil
}

func insertModerationLog(c *fiber.Ctx, tx pgx.Tx, documentID, step, decision, rejectReason, byUserID string) *apperrors.AppError {
	if _, err := tx.Exec(c.Context(),
		`INSERT INTO document_moderation_log (document_id, step, decision, reject_reason, by_user_id) VALUES ($1,$2,$3,$4,$5)`,
		documentID, step, decision, nullableString(rejectReason), byUserID); err != nil {
		return apperrors.ErrInternal
	}
	return nil
}

func handleEditorReviewDocument(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	userID := currentUserID(c)
	if _, aerr := requireMinRole(c, tx, userID, roleEditor); aerr != nil {
		return nil, aerr
	}
	id := workspaces.PathParam(c, "id")
	decision := stringField(body, "decision")
	rejectReason := stringField(body, "reject_reason")
	if decision == "reject" && rejectReason == "" {
		return nil, apperrors.New(422, "VAL_INVALID_PARAMETERS", "reject_reason là bắt buộc khi reject.")
	}

	d, derr := fetchDocumentByID(c.Context(), tx, id)
	if derr != nil {
		return nil, apperrors.New(404, "TRAM_DOCUMENT_NOT_FOUND", "Không tìm thấy tài liệu.")
	}

	newStatus := docStatusPendingAdmin
	if decision == "reject" {
		newStatus = docStatusRejected
	}
	if _, err := tx.Exec(c.Context(), `UPDATE documents SET status = $1, updated_at = NOW() WHERE id = $2`, newStatus, d.id); err != nil {
		return nil, apperrors.ErrInternal
	}
	if aerr := insertModerationLog(c, tx, d.id, "editor_review", decision, rejectReason, userID); aerr != nil {
		return nil, aerr
	}
	if decision == "reject" {
		if aerr := notifyUser(c, tx, d.uploaderID, "document_rejected",
			fmt.Sprintf(`Tài liệu "%s" bị từ chối ở bước biên tập: %s`, d.title, rejectReason)); aerr != nil {
			return nil, aerr
		}
	}
	return map[string]interface{}{"id": d.id, "status": newStatus}, nil
}

func handleAdminReviewDocument(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	userID := currentUserID(c)
	if aerr := requireUserRole(c, tx, userID, roleAdmin); aerr != nil {
		return nil, aerr
	}
	id := workspaces.PathParam(c, "id")
	decision := stringField(body, "decision")
	rejectReason := stringField(body, "reject_reason")
	if decision == "reject" && rejectReason == "" {
		return nil, apperrors.New(422, "VAL_INVALID_PARAMETERS", "reject_reason là bắt buộc khi reject.")
	}

	d, derr := fetchDocumentByID(c.Context(), tx, id)
	if derr != nil {
		return nil, apperrors.New(404, "TRAM_DOCUMENT_NOT_FOUND", "Không tìm thấy tài liệu.")
	}

	var publishedAt interface{}
	newStatus := docStatusRejected
	if decision == "publish" {
		newStatus = docStatusPublished
		now := time.Now()
		publishedAt = now
	}
	if _, err := tx.Exec(c.Context(), `UPDATE documents SET status = $1, published_at = $2, updated_at = NOW() WHERE id = $3`,
		newStatus, publishedAt, d.id); err != nil {
		return nil, apperrors.ErrInternal
	}
	if aerr := insertModerationLog(c, tx, d.id, "admin_review", decision, rejectReason, userID); aerr != nil {
		return nil, aerr
	}

	if decision == "publish" {
		if aerr := notifyUser(c, tx, d.uploaderID, "document_published",
			fmt.Sprintf(`Tài liệu "%s" đã được xuất bản.`, d.title)); aerr != nil {
			return nil, aerr
		}
	} else {
		if aerr := notifyUser(c, tx, d.uploaderID, "document_rejected",
			fmt.Sprintf(`Tài liệu "%s" bị từ chối: %s`, d.title, rejectReason)); aerr != nil {
			return nil, aerr
		}
	}

	resp := map[string]interface{}{"id": d.id, "status": newStatus}
	if publishedAt != nil {
		resp["published_at"] = publishedAt
	}
	return resp, nil
}

func handleGetDocumentModerationLog(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	userID := currentUserID(c)
	id := workspaces.PathParam(c, "id")
	d, derr := fetchDocumentByID(c.Context(), tx, id)
	if derr != nil {
		return nil, apperrors.New(404, "TRAM_DOCUMENT_NOT_FOUND", "Không tìm thấy tài liệu.")
	}
	role, aerr := currentUserRole(c, tx, userID)
	if aerr != nil {
		return nil, aerr
	}
	isOwner := d.uploaderID != nil && *d.uploaderID == userID
	if role != roleEditor && role != roleAdmin && !isOwner {
		return nil, apperrors.New(403, "TRAM_FORBIDDEN_ROLE", "Tài khoản của bạn không có quyền thực hiện thao tác này.")
	}

	rows, err := tx.Query(c.Context(), `
		SELECT step, decision, by_user_id, created_at FROM document_moderation_log
		WHERE document_id = $1 ORDER BY created_at ASC`, d.id)
	if err != nil {
		return nil, apperrors.ErrInternal
	}
	defer rows.Close()

	items := []map[string]interface{}{}
	for rows.Next() {
		var step, decision string
		var by *string
		var at time.Time
		if err := rows.Scan(&step, &decision, &by, &at); err != nil {
			return nil, apperrors.ErrInternal
		}
		items = append(items, map[string]interface{}{"step": step, "decision": decision, "by": strOrNil(by), "at": at})
	}
	return map[string]interface{}{"items": items}, nil
}
