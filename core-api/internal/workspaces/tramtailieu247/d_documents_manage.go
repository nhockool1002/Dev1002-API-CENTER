// Package tramtailieu247 (documents_manage.go) — Nhóm D: Tài liệu — Cộng tác viên & Quản trị
// nội dung (D1-D6).
//
// Theo yêu cầu người dùng: BỎ QUA hoàn toàn bước "tự quét virus/mã độc" của D2 — tài liệu
// tạo xong đi thẳng vào pending_editor, không có trạng thái pending_antivirus trung gian
// như ví dụ response gốc trong Order Format. Người dùng tự kiểm tra file thủ công trước khi
// đẩy lên.
package tramtailieu247

import (
	"fmt"
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/jackc/pgx/v5"

	apperrors "dev1002-api-center/core-api/internal/errors"
	"dev1002-api-center/core-api/internal/storage"
	"dev1002-api-center/core-api/internal/workspaces"
)

const maxUploadSizeBytes = 50 * 1024 * 1024 // 50MB

var allowedDocumentContentTypes = map[string]string{
	"application/pdf": "pdf",
	"application/vnd.openxmlformats-officedocument.wordprocessingml.document":   "docx",
	"application/vnd.openxmlformats-officedocument.presentationml.presentation": "pptx",
}

// fileFormatFromR2Key suy ra định dạng file (PDF/DOCX/PPTX/XLSX, chữ HOA — khớp đúng enum
// DocumentFormat phía frontend) từ phần mở rộng trong r2_key. Dùng ở MỌI nơi insert document
// (D2 CREATE_DOCUMENT, K3 bulk import, seedimport CLI) thay vì để cột file_format luôn NULL —
// SEARCH_DOCUMENTS filter theo "format" (xem c_documents_public.go) cần cột này có giá trị.
func fileFormatFromR2Key(r2Key string) *string {
	idx := strings.LastIndex(r2Key, ".")
	if idx < 0 || idx == len(r2Key)-1 {
		return nil
	}
	format := strings.ToUpper(r2Key[idx+1:])
	return &format
}

func init() {
	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "CREATE_DOCUMENT_UPLOAD_URL", HTTPMethod: "POST", RoutePath: "/documents/upload-url",
		Description: "Lấy presigned URL để cộng tác viên upload file (PDF/DOCX/PPTX) lên R2.",
		AuthLevel:   "APP_SIGN_USER_JWT", RequireUserJWT: true,
		RequestSchema: []workspaces.ParamSpec{
			{Name: "file_name", In: "body", Type: "string", Required: true, MaxLength: 255},
			{Name: "file_size", In: "body", Type: "number", Required: true},
			{Name: "content_type", In: "body", Type: "string", Required: true},
		},
		SuccessSample: map[string]interface{}{"upload_url": "https://r2.../presigned-put...", "r2_key": "documents/2026/uuid.pdf", "expires_in": 600},
		BusinessErrors: []workspaces.BusinessError{
			{Code: "TRAM_DOC_UNSUPPORTED_FORMAT", HTTPStatus: 400, Message: "Chỉ hỗ trợ PDF, DOCX, PPTX."},
			{Code: "TRAM_DOC_FILE_TOO_LARGE", HTTPStatus: 400, Message: "File vượt quá dung lượng tối đa cho phép."},
		},
		Changelog: []workspaces.ChangelogEntry{{Version: "1.0.0", Date: "2026-12-02", Note: "Khởi tạo upload-url tài liệu."}},
		Handler:   handleCreateDocumentUploadURL,
	})

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "CREATE_DOCUMENT", HTTPMethod: "POST", RoutePath: "/documents",
		Description: "Tạo tài liệu mới sau khi đã upload file lên R2 — vào thẳng pending_editor (không quét virus).",
		AuthLevel:   "APP_SIGN_USER_JWT", RequireUserJWT: true,
		RequestSchema: []workspaces.ParamSpec{
			{Name: "title", In: "body", Type: "string", Required: true, MaxLength: 500},
			{Name: "description", In: "body", Type: "string", Required: true},
			{Name: "level", In: "body", Type: "string", Required: true},
			{Name: "subject", In: "body", Type: "string", Required: true},
			{Name: "document_type", In: "body", Type: "string", Required: true},
			{Name: "school_year", In: "body", Type: "string"},
			{Name: "has_answer", In: "body", Type: "boolean", Required: true},
			{Name: "r2_key", In: "body", Type: "string", Required: true},
			{Name: "cover_image_r2_key", In: "body", Type: "string"},
			{Name: "source_name", In: "body", Type: "string"},
			{Name: "source_url", In: "body", Type: "string"},
		},
		SuccessSample: map[string]interface{}{"id": "uuid", "status": "pending_editor"},
		BusinessErrors: []workspaces.BusinessError{
			{Code: "TRAM_DOC_FILE_NOT_UPLOADED", HTTPStatus: 400, Message: "File chưa được upload."},
		},
		Changelog: []workspaces.ChangelogEntry{{Version: "1.0.0", Date: "2026-12-02", Note: "Khởi tạo tạo tài liệu (không quét virus theo yêu cầu)."}},
		Handler:   handleCreateDocument,
	})

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "UPDATE_DOCUMENT", HTTPMethod: "PUT", RoutePath: "/documents/:id",
		Description: "Sửa metadata tài liệu. Published + sửa bởi collaborator -> tự chuyển lại pending_editor.",
		AuthLevel:   "APP_SIGN_USER_JWT", RequireUserJWT: true,
		SuccessSample: map[string]interface{}{"id": "uuid", "status": "pending_editor"},
		Changelog:     []workspaces.ChangelogEntry{{Version: "1.0.0", Date: "2026-12-02", Note: "Khởi tạo sửa tài liệu."}},
		Handler:       handleUpdateDocument,
	})

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "DELETE_DOCUMENT", HTTPMethod: "DELETE", RoutePath: "/documents/:id",
		Description: "Xóa tài liệu (editor/admin, hoặc chủ sở hữu khi còn draft).",
		AuthLevel:   "APP_SIGN_USER_JWT", RequireUserJWT: true,
		SuccessSample: map[string]interface{}{"deleted": true},
		Changelog:     []workspaces.ChangelogEntry{{Version: "1.0.0", Date: "2026-12-02", Note: "Khởi tạo xóa tài liệu."}},
		Handler:       handleDeleteDocument,
	})

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "ADMIN_LIST_ALL_DOCUMENTS", HTTPMethod: "GET", RoutePath: "/admin/documents",
		Description: "Danh sách tài liệu mọi trạng thái cho trang quản trị nội dung.",
		AuthLevel:   "APP_SIGN_USER_JWT", RequireUserJWT: true,
		SuccessSample: map[string]interface{}{"total": 40, "items": []interface{}{map[string]interface{}{
			"id": "uuid", "title": "...", "status": "pending_editor", "uploader_id": "uuid",
		}}},
		Changelog: []workspaces.ChangelogEntry{{Version: "1.0.0", Date: "2026-12-02", Note: "Khởi tạo danh sách quản trị tài liệu."}},
		Handler:   handleAdminListAllDocuments,
	})

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "REPORT_DOCUMENT_COPYRIGHT", HTTPMethod: "POST", RoutePath: "/documents/:id/report",
		Description: "Form report vi phạm bản quyền — không bắt buộc đăng nhập.", AuthLevel: "APP_SIGN",
		RequestSchema: []workspaces.ParamSpec{
			{Name: "reason", In: "body", Type: "string", Required: true},
			{Name: "contact_email", In: "body", Type: "string"},
		},
		SuccessSample: map[string]interface{}{"report_id": "uuid", "status": "received"},
		Changelog:     []workspaces.ChangelogEntry{{Version: "1.0.0", Date: "2026-12-02", Note: "Khởi tạo report bản quyền."}},
		Handler:       handleReportDocumentCopyright,
	})
}

func handleCreateDocumentUploadURL(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	if _, aerr := requireMinRole(c, tx, currentUserID(c), roleCollaborator); aerr != nil {
		return nil, aerr
	}
	fileName := stringField(body, "file_name")
	contentType := stringField(body, "content_type")
	fileSizeF, _ := numberField(body, "file_size")

	ext, ok := allowedDocumentContentTypes[contentType]
	if !ok {
		return nil, apperrors.New(400, "TRAM_DOC_UNSUPPORTED_FORMAT", "Chỉ hỗ trợ PDF, DOCX, PPTX.")
	}
	if fileSizeF <= 0 || int64(fileSizeF) > maxUploadSizeBytes {
		return nil, apperrors.New(400, "TRAM_DOC_FILE_TOO_LARGE", "File vượt quá dung lượng tối đa cho phép.")
	}
	_ = fileName

	store := workspaces.Storage()
	if store == nil {
		return nil, apperrors.ErrInternal
	}
	set, err := store.LoadTx(c.Context(), tx)
	if err != nil {
		return nil, apperrors.ErrInternal
	}

	r2Key := fmt.Sprintf("%sdocuments/%d/%s.%s", storage.AppFolderPrefix(appCode), time.Now().Year(), newUUID(), ext)
	const expiresIn = 600 * time.Second
	uploadURL, perr := storage.PresignPutObject(c.Context(), set, r2Key, contentType, expiresIn)
	if perr != nil {
		return nil, apperrors.ErrInternal
	}
	return map[string]interface{}{"upload_url": uploadURL, "r2_key": r2Key, "expires_in": 600}, nil
}

func handleCreateDocument(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	userID := currentUserID(c)
	if _, aerr := requireMinRole(c, tx, userID, roleCollaborator); aerr != nil {
		return nil, aerr
	}

	r2Key := stringField(body, "r2_key")
	store := workspaces.Storage()
	if store == nil {
		return nil, apperrors.ErrInternal
	}
	set, err := store.LoadTx(c.Context(), tx)
	if err != nil {
		return nil, apperrors.ErrInternal
	}
	exists, herr := storage.HeadObject(c.Context(), set, r2Key)
	if herr != nil {
		return nil, apperrors.ErrInternal
	}
	if !exists {
		return nil, apperrors.New(400, "TRAM_DOC_FILE_NOT_UPLOADED", "File chưa được upload.")
	}

	title := stringField(body, "title")
	slug := documentSlug(title)

	var id string
	row := tx.QueryRow(c.Context(), `
		INSERT INTO documents (slug, title, description, level_id, subject_id, document_type_id, school_year,
			has_answer, file_format, r2_key, cover_image_r2_key, source_name, source_url, tags, source, status, uploader_id)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,'manual','pending_editor',$15)
		RETURNING id`,
		slug, title, stringField(body, "description"),
		nullableUUID(stringField(body, "level")), nullableUUID(stringField(body, "subject")), nullableUUID(stringField(body, "document_type")),
		nullableString(stringField(body, "school_year")), boolField(body, "has_answer"), fileFormatFromR2Key(r2Key), r2Key,
		nullableString(stringField(body, "cover_image_r2_key")), nullableString(stringField(body, "source_name")),
		nullableString(stringField(body, "source_url")), stringSliceField(body, "tags"), userID)
	if err := row.Scan(&id); err != nil {
		return nil, apperrors.ErrInternal
	}
	return map[string]interface{}{"id": id, "status": docStatusPendingEditor}, nil
}

// documentSlug tạo slug duy nhất "{slug}-{8 ký tự đầu uuid}" từ title — tránh đụng slug cũ khi
// 2 tài liệu trùng tên.
//
// PHẢI là 1 segment URL sạch, KHÔNG chứa "/": GET_DOCUMENT_DETAIL (route "/documents/:slug")
// so khớp slug theo đúng 1 segment path (xem MatchRoutePath, endpoint_store.go) — một slug có
// chứa "/" (như bản cũ "/tai-lieu/{slug}-{uuid8}") không bao giờ khớp được với :slug, khiến
// endpoint này 404 TRAM_DOCUMENT_NOT_FOUND với MỌI tài liệu (bug đã được báo cáo và xác nhận).
// Tiền tố trang "/tai-lieu/" là quy ước route của frontend, không phải một phần của slug lưu
// trữ — xem handleGetSEOSitemapEntries (j_seo.go) nơi tiền tố này được ghép vào khi build URL
// đầy đủ cho sitemap.
func documentSlug(title string) string {
	return slugify(title) + "-" + newUUID()[:8]
}

func handleUpdateDocument(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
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
	isEditorOrAdmin := role == roleEditor || role == roleAdmin
	if !isOwner && !isEditorOrAdmin {
		return nil, apperrors.New(403, "TRAM_FORBIDDEN_ROLE", "Tài khoản của bạn không có quyền thực hiện thao tác này.")
	}

	sets := []string{}
	args := []interface{}{}
	add := func(col string, val interface{}) {
		args = append(args, val)
		sets = append(sets, fmt.Sprintf("%s = $%d", col, len(args)))
	}
	if v, ok := body["title"].(string); ok && v != "" {
		add("title", v)
	}
	if v, ok := body["description"].(string); ok {
		add("description", v)
	}
	if v, ok := body["level"].(string); ok && v != "" {
		add("level_id", v)
	}
	if v, ok := body["subject"].(string); ok && v != "" {
		add("subject_id", v)
	}
	if v, ok := body["document_type"].(string); ok && v != "" {
		add("document_type_id", v)
	}
	if v, ok := body["school_year"].(string); ok {
		add("school_year", v)
	}
	if v, ok := body["has_answer"].(bool); ok {
		add("has_answer", v)
	}
	if v, ok := body["source_name"].(string); ok {
		add("source_name", v)
	}
	if v, ok := body["source_url"].(string); ok {
		add("source_url", v)
	}
	if v, ok := body["cover_image_r2_key"].(string); ok {
		add("cover_image_r2_key", v)
	}
	if v := stringSliceField(body, "tags"); v != nil {
		add("tags", v)
	}

	newStatus := d.status
	if d.status == docStatusPublished && !isEditorOrAdmin {
		newStatus = docStatusPendingEditor
		add("status", newStatus)
		add("published_at", nil)
	}

	if len(sets) == 0 {
		return map[string]interface{}{"id": d.id, "status": newStatus}, nil
	}
	args = append(args, id)
	query := fmt.Sprintf("UPDATE documents SET %s, updated_at = NOW() WHERE id = $%d", strings.Join(sets, ", "), len(args))
	if _, err := tx.Exec(c.Context(), query, args...); err != nil {
		return nil, apperrors.ErrInternal
	}
	return map[string]interface{}{"id": id, "status": newStatus}, nil
}

func handleDeleteDocument(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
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
	isOwnerDraft := d.uploaderID != nil && *d.uploaderID == userID && d.status == docStatusDraft
	isEditorOrAdmin := role == roleEditor || role == roleAdmin
	if !isOwnerDraft && !isEditorOrAdmin {
		return nil, apperrors.New(403, "TRAM_FORBIDDEN_ROLE", "Tài khoản của bạn không có quyền thực hiện thao tác này.")
	}

	if _, err := tx.Exec(c.Context(), `DELETE FROM documents WHERE id = $1`, id); err != nil {
		return nil, apperrors.ErrInternal
	}
	return map[string]interface{}{"deleted": true}, nil
}

func handleAdminListAllDocuments(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	if _, aerr := requireMinRole(c, tx, currentUserID(c), roleEditor); aerr != nil {
		return nil, aerr
	}
	status := c.Query("status")
	uploaderID := c.Query("uploader_id")
	page := c.QueryInt("page", 1)
	pageSize := c.QueryInt("page_size", 20)
	if page < 1 {
		page = 1
	}
	if pageSize < 1 || pageSize > 100 {
		pageSize = 20
	}

	where := "WHERE ($1 = '' OR status = $1) AND ($2 = '' OR uploader_id = $2::uuid)"
	var total int
	if err := tx.QueryRow(c.Context(), "SELECT COUNT(*) FROM documents "+where, status, uploaderID).Scan(&total); err != nil {
		return nil, apperrors.ErrInternal
	}

	rows, err := tx.Query(c.Context(), fmt.Sprintf(`
		SELECT id, title, status, uploader_id FROM documents %s
		ORDER BY created_at DESC LIMIT %d OFFSET %d`, where, pageSize, (page-1)*pageSize), status, uploaderID)
	if err != nil {
		return nil, apperrors.ErrInternal
	}
	defer rows.Close()

	items := []map[string]interface{}{}
	for rows.Next() {
		var id, title, st string
		var uploader *string
		if err := rows.Scan(&id, &title, &st, &uploader); err != nil {
			return nil, apperrors.ErrInternal
		}
		items = append(items, map[string]interface{}{"id": id, "title": title, "status": st, "uploader_id": strOrNil(uploader)})
	}
	return map[string]interface{}{"total": total, "items": items}, nil
}

func handleReportDocumentCopyright(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	id := workspaces.PathParam(c, "id")
	if _, err := fetchDocumentByID(c.Context(), tx, id); err != nil {
		return nil, apperrors.New(404, "TRAM_DOCUMENT_NOT_FOUND", "Không tìm thấy tài liệu.")
	}

	var reportID string
	row := tx.QueryRow(c.Context(),
		`INSERT INTO document_reports (document_id, reason, contact_email) VALUES ($1,$2,$3) RETURNING id`,
		id, stringField(body, "reason"), nullableString(stringField(body, "contact_email")))
	if err := row.Scan(&reportID); err != nil {
		return nil, apperrors.ErrInternal
	}
	return map[string]interface{}{"report_id": reportID, "status": "received"}, nil
}
