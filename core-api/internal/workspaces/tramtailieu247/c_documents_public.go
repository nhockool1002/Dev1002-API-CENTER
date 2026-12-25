// Package tramtailieu247 (documents_public.go) — bảng "documents" dùng chung cho cả Nhóm C
// (truy cập công khai) và Nhóm D/E/F (quản trị/kiểm duyệt/tương tác), cùng các handler C1-C4.
package tramtailieu247

import (
	"context"
	"fmt"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	apperrors "dev1002-api-center/core-api/internal/errors"
	"dev1002-api-center/core-api/internal/storage"
	"dev1002-api-center/core-api/internal/workspaces"
)

func init() {
	workspaces.RegisterMigration(appCode, `
		CREATE TABLE IF NOT EXISTS documents (
			id                 UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			slug               VARCHAR(500) NOT NULL UNIQUE,
			title              VARCHAR(500) NOT NULL,
			description        TEXT NOT NULL DEFAULT '',
			level_id           UUID REFERENCES taxonomy_nodes(id),
			subject_id         UUID REFERENCES taxonomy_nodes(id),
			document_type_id   UUID REFERENCES taxonomy_nodes(id),
			school_year        VARCHAR(20),
			has_answer         BOOLEAN NOT NULL DEFAULT false,
			page_count         INT,
			file_format        VARCHAR(20),
			r2_key             VARCHAR(500) NOT NULL,
			cover_image_r2_key VARCHAR(500),
			source_name        VARCHAR(255),
			source_url         VARCHAR(1000),
			tags               TEXT[] NOT NULL DEFAULT '{}',
			source             VARCHAR(20) NOT NULL DEFAULT 'manual',
			copyright_risk     VARCHAR(10),
			content_hash       VARCHAR(128),
			status             VARCHAR(20) NOT NULL DEFAULT 'draft',
			uploader_id        UUID REFERENCES users(id),
			download_count     BIGINT NOT NULL DEFAULT 0,
			view_count         BIGINT NOT NULL DEFAULT 0,
			rating_avg         NUMERIC(3,2) NOT NULL DEFAULT 0,
			rating_count       INT NOT NULL DEFAULT 0,
			takedown           BOOLEAN NOT NULL DEFAULT false,
			published_at       TIMESTAMPTZ,
			created_at         TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			updated_at         TIMESTAMPTZ NOT NULL DEFAULT NOW()
		);
		CREATE INDEX IF NOT EXISTS documents_status_idx ON documents (status);
		CREATE INDEX IF NOT EXISTS documents_uploader_idx ON documents (uploader_id);
		CREATE INDEX IF NOT EXISTS documents_taxonomy_idx ON documents (level_id, subject_id, document_type_id);
		ALTER TABLE documents ADD COLUMN IF NOT EXISTS search_vector tsvector
			GENERATED ALWAYS AS (to_tsvector('simple', coalesce(title,'') || ' ' || coalesce(description,''))) STORED;
		CREATE INDEX IF NOT EXISTS documents_search_idx ON documents USING GIN (search_vector);
	`)

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "SEARCH_DOCUMENTS", HTTPMethod: "GET", RoutePath: "/documents",
		Description: "Full-text search + filter (q, category/category_id, subject/subject_id, format, document_type, " +
			"school_year, has_answer) cho trang danh mục/kết quả tìm kiếm.", AuthLevel: "APP_SIGN",
		SuccessSample: map[string]interface{}{"total": 128, "page": 1, "items": []interface{}{map[string]interface{}{
			"id": "uuid", "slug": "de-thi-toan-12-ma-115-2026-a1b2c3d4", "title": "Đề thi Toán 12 mã đề 115 (2026)",
			"has_answer": true, "download_count": 540, "rating_avg": 4.6, "cover_image_url": "...",
			"category_id": "uuid", "category": "THPT", "subject_id": "uuid", "subject": "Toán",
			"format": "PDF", "description": "...",
		}}},
		BusinessErrors: []workspaces.BusinessError{
			{Code: "VAL_INVALID_PARAMETERS", HTTPStatus: 422, Message: "category_id/subject_id không đúng định dạng UUID."},
		},
		Changelog: []workspaces.ChangelogEntry{
			{Version: "1.0.0", Date: "2026-12-02", Note: "Khởi tạo tìm kiếm tài liệu."},
			{Version: "1.1.0", Date: "2026-12-03", Note: "Trả thêm category_id/category/subject_id/subject/format/description mỗi item; " +
				"hỗ trợ lọc qua category_id/subject_id (UUID) hoặc category/subject (tên/slug); " +
				"category_id/subject_id sai định dạng trả 422 thay vì crash 500."},
		},
		Handler: handleSearchDocuments,
	})

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "GET_DOCUMENT_DETAIL", HTTPMethod: "GET", RoutePath: "/documents/:slug",
		Description: "Trang chi tiết tài liệu — tự tăng view_count.", AuthLevel: "APP_SIGN",
		SuccessSample: map[string]interface{}{
			"id": "uuid", "slug": "...", "title": "...", "status": "published",
		},
		BusinessErrors: []workspaces.BusinessError{
			{Code: "TRAM_DOCUMENT_NOT_FOUND", HTTPStatus: 404, Message: "Không tìm thấy tài liệu."},
		},
		Changelog: []workspaces.ChangelogEntry{{Version: "1.0.0", Date: "2026-12-02", Note: "Khởi tạo chi tiết tài liệu."}},
		Handler:   handleGetDocumentDetail,
	})

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "GET_RELATED_DOCUMENTS", HTTPMethod: "GET", RoutePath: "/documents/:id/related",
		Description: "Tài liệu liên quan (cùng taxonomy).", AuthLevel: "APP_SIGN",
		SuccessSample: map[string]interface{}{"items": []interface{}{map[string]interface{}{"id": "uuid", "slug": "...", "title": "..."}}},
		Changelog:     []workspaces.ChangelogEntry{{Version: "1.0.0", Date: "2026-12-02", Note: "Khởi tạo tài liệu liên quan."}},
		Handler:       handleGetRelatedDocuments,
	})

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "DOWNLOAD_DOCUMENT", HTTPMethod: "POST", RoutePath: "/documents/:id/download",
		Description: "Tăng download_count, trả URL tải thật (ký sẵn/tạm thời) — chống hotlink.", AuthLevel: "APP_SIGN",
		SuccessSample: map[string]interface{}{"download_url": "https://r2.../signed...", "expires_in": 300},
		BusinessErrors: []workspaces.BusinessError{
			{Code: "TRAM_DOCUMENT_TAKEDOWN", HTTPStatus: 410, Message: "Tài liệu này đã ngừng cung cấp."},
		},
		Changelog: []workspaces.ChangelogEntry{{Version: "1.0.0", Date: "2026-12-02", Note: "Khởi tạo tải tài liệu."}},
		Handler:   handleDownloadDocument,
	})
}

type documentRecord struct {
	id, slug, title, description           string
	levelID, subjectID, documentTypeID     *string
	schoolYear, fileFormat                 *string
	pageCount                              *int
	hasAnswer                              bool
	r2Key                                  string
	coverImageR2Key, sourceName, sourceURL *string
	tags                                   []string
	source, status                         string
	copyrightRisk                          *string
	uploaderID                             *string
	downloadCount, viewCount               int64
	ratingAvg                              float64
	ratingCount                            int
	takedown                               bool
	publishedAt                            *time.Time
	createdAt, updatedAt                   time.Time
}

const documentColumns = `id, slug, title, description, level_id, subject_id, document_type_id, school_year, page_count,
	file_format, has_answer, r2_key, cover_image_r2_key, source_name, source_url, tags, source, status, copyright_risk,
	uploader_id, download_count, view_count, rating_avg, rating_count, takedown, published_at, created_at, updated_at`

func scanDocument(row interface {
	Scan(dest ...interface{}) error
}) (*documentRecord, error) {
	var d documentRecord
	if err := row.Scan(&d.id, &d.slug, &d.title, &d.description, &d.levelID, &d.subjectID, &d.documentTypeID,
		&d.schoolYear, &d.pageCount, &d.fileFormat, &d.hasAnswer, &d.r2Key, &d.coverImageR2Key, &d.sourceName,
		&d.sourceURL, &d.tags, &d.source, &d.status, &d.copyrightRisk, &d.uploaderID, &d.downloadCount,
		&d.viewCount, &d.ratingAvg, &d.ratingCount, &d.takedown, &d.publishedAt, &d.createdAt, &d.updatedAt); err != nil {
		return nil, err
	}
	return &d, nil
}

func strOrNil(p *string) interface{} {
	if p == nil {
		return nil
	}
	return *p
}

func intOrNil(p *int) interface{} {
	if p == nil {
		return nil
	}
	return *p
}

func timeOrNil(p *time.Time) interface{} {
	if p == nil {
		return nil
	}
	return *p
}

// publicOrPresignedURL trả URL công khai lâu dài (nếu đã cấu hình public_base_url cho R2
// bucket) hoặc URL tải tạm thời (presigned GET, 1h) khi chưa cấu hình domain công khai.
func publicOrPresignedURL(ctx context.Context, tx pgx.Tx, key string) (string, error) {
	if key == "" {
		return "", nil
	}
	store := workspaces.Storage()
	if store == nil {
		return "", nil
	}
	set, err := store.LoadTx(ctx, tx)
	if err != nil {
		return "", nil
	}
	if set.PublicBaseURL != "" {
		return fmt.Sprintf("%s/%s", set.PublicBaseURL, key), nil
	}
	return storage.PresignGetObject(ctx, set, key, time.Hour)
}

// documentSearchItem gắn kèm category/subject (tên hiển thị, lấy qua JOIN taxonomy_nodes trong
// handleSearchDocuments) bên cạnh category_id/subject_id — frontend cần cả 2 để vừa hiển thị vừa
// gom nhóm theo taxonomy (xem bug report "SEARCH_DOCUMENTS thiếu dữ liệu phân loại").
func documentSearchItem(c *fiber.Ctx, tx pgx.Tx, d *documentRecord, categoryName, subjectName *string) map[string]interface{} {
	coverURL, _ := publicOrPresignedURL(c.Context(), tx, strOrNilString(d.coverImageR2Key))
	return map[string]interface{}{
		"id": d.id, "slug": d.slug, "title": d.title, "description": d.description, "has_answer": d.hasAnswer,
		"download_count": d.downloadCount, "rating_avg": d.ratingAvg, "cover_image_url": nullableString(coverURL),
		"category_id": strOrNil(d.levelID), "category": strOrNil(categoryName),
		"subject_id": strOrNil(d.subjectID), "subject": strOrNil(subjectName),
		"format": strOrNil(d.fileFormat),
	}
}

// noMatchFilterUUID là UUID không thể tồn tại thật — dùng làm filter khi client chỉ định
// category/subject/document_type nhưng không khớp danh mục nào, để trả về 0 kết quả một cách rõ
// ràng (KHÔNG được âm thầm bỏ qua filter, đó chính là gốc của bug đã báo cáo trước).
const noMatchFilterUUID = "00000000-0000-0000-0000-000000000000"

// resolveTaxonomyFilterID nhận "level" param của client — có thể là UUID (category_id/subject_id
// hợp lệ) hoặc tên/slug hiển thị (category/subject) — và trả về đúng 1 taxonomy_node id ở
// taxonomyLevel khớp, tùy chọn giới hạn theo parent_id (dùng để disambiguate subject trùng tên
// giữa nhiều Bậc học, ví dụ "Tiếng Anh" tồn tại dưới cả Tiểu học/THCS/THPT/Ngoại ngữ).
func resolveTaxonomyFilterID(ctx context.Context, tx pgx.Tx, raw string, taxonomyLevel int, parentID string) string {
	if raw == "" {
		return ""
	}
	if _, err := uuid.Parse(raw); err == nil {
		return raw
	}
	var id string
	var lookupErr error
	if parentID != "" && parentID != noMatchFilterUUID {
		lookupErr = tx.QueryRow(ctx,
			`SELECT id FROM taxonomy_nodes WHERE level = $1 AND parent_id = $2 AND (lower(slug) = lower($3) OR name ILIKE $3) LIMIT 1`,
			taxonomyLevel, parentID, raw).Scan(&id)
	} else {
		lookupErr = tx.QueryRow(ctx,
			`SELECT id FROM taxonomy_nodes WHERE level = $1 AND (lower(slug) = lower($2) OR name ILIKE $2) LIMIT 1`,
			taxonomyLevel, raw).Scan(&id)
	}
	if lookupErr != nil {
		return noMatchFilterUUID
	}
	return id
}

func strOrNilString(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func nullableString(s string) interface{} {
	if s == "" {
		return nil
	}
	return s
}

func documentDetailItem(c *fiber.Ctx, tx pgx.Tx, d *documentRecord) map[string]interface{} {
	coverURL, _ := publicOrPresignedURL(c.Context(), tx, strOrNilString(d.coverImageR2Key))
	var previewImages []string
	if coverURL != "" {
		previewImages = []string{coverURL}
	}
	return map[string]interface{}{
		"id": d.id, "slug": d.slug, "title": d.title, "description": d.description,
		"level": d.levelID, "subject": d.subjectID, "document_type": d.documentTypeID,
		"school_year": strOrNil(d.schoolYear), "has_answer": d.hasAnswer, "page_count": intOrNil(d.pageCount),
		"file_format": strOrNil(d.fileFormat), "preview_images": previewImages,
		"source_name": strOrNil(d.sourceName), "source_url": strOrNil(d.sourceURL),
		"download_count": d.downloadCount, "view_count": d.viewCount,
		"rating_avg": d.ratingAvg, "rating_count": d.ratingCount, "status": d.status,
		"tags": d.tags, "created_at": d.createdAt, "updated_at": d.updatedAt,
	}
}

func handleSearchDocuments(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	q := c.Query("q")
	documentType := c.Query("document_type")
	schoolYear := c.Query("school_year")
	hasAnswerStr := c.Query("has_answer")
	sort := c.Query("sort", "newest")
	page := c.QueryInt("page", 1)
	pageSize := c.QueryInt("page_size", 20)
	if page < 1 {
		page = 1
	}
	if pageSize < 1 || pageSize > 100 {
		pageSize = 20
	}

	// category_id/subject_id là tham số "khẳng định UUID" — client gọi trực tiếp bằng id thật
	// (lấy từ LIST_TAXONOMY) nên sai định dạng ở đây luôn là lỗi của client, trả 422 rõ ràng chứ
	// không để Postgres ::uuid cast crash thành 500 (bug report "Vấn đề 3").
	categoryIDParam := c.Query("category_id")
	if categoryIDParam != "" {
		if _, err := uuid.Parse(categoryIDParam); err != nil {
			return nil, apperrors.New(422, "VAL_INVALID_PARAMETERS", "category_id không đúng định dạng UUID.")
		}
	}
	subjectIDParam := c.Query("subject_id")
	if subjectIDParam != "" {
		if _, err := uuid.Parse(subjectIDParam); err != nil {
			return nil, apperrors.New(422, "VAL_INVALID_PARAMETERS", "subject_id không đúng định dạng UUID.")
		}
	}

	// "category"/"level" lọc theo Bậc học (taxonomy level=1): nhận UUID (category_id cũ gọi qua
	// "level") HOẶC tên/slug hiển thị ("THCS", "Tiểu học") — không khớp danh mục nào thì trả 0
	// kết quả (không âm thầm bỏ qua filter), KHÔNG crash. Thứ tự ưu tiên khi client gửi nhiều alias
	// cùng lúc: category_id > level > category.
	level := categoryIDParam
	if level == "" {
		if rawLevel := c.Query("level"); rawLevel != "" {
			level = resolveTaxonomyFilterID(c.Context(), tx, rawLevel, 1, "")
		} else if category := c.Query("category"); category != "" {
			level = resolveTaxonomyFilterID(c.Context(), tx, category, 1, "")
		}
	}

	// "subject" cùng cơ chế, lọc theo Môn học (taxonomy level=2) — nhận UUID (subject_id) hoặc
	// tên/slug ("Tiếng Anh"); khi đã resolve được level, giới hạn tra cứu theo đúng Bậc học đó để
	// phân biệt các Môn trùng tên giữa nhiều Bậc học (ví dụ "Tiếng Anh" tồn tại dưới cả Tiểu
	// học/THCS/THPT/Ngoại ngữ) — tránh khớp nhầm sang môn của bậc khác.
	subjectRaw := subjectIDParam
	if subjectRaw == "" {
		subjectRaw = c.Query("subject")
	}
	subject := resolveTaxonomyFilterID(c.Context(), tx, subjectRaw, 2, level)

	// document_type: chỉ nhận UUID (chưa có yêu cầu lọc theo tên); giá trị không phải UUID coi
	// như không khớp danh mục nào (0 kết quả) thay vì để ::uuid cast crash.
	if documentType != "" {
		if _, err := uuid.Parse(documentType); err != nil {
			documentType = noMatchFilterUUID
		}
	}

	// "format" lọc theo file_format (PDF/DOCX/PPTX/XLSX) — tên tham số client thật sự dùng.
	format := c.Query("format")

	where := `WHERE status = 'published'
		AND ($1 = '' OR search_vector @@ websearch_to_tsquery('simple', $1))
		AND ($2 = '' OR level_id = $2::uuid)
		AND ($3 = '' OR subject_id = $3::uuid)
		AND ($4 = '' OR document_type_id = $4::uuid)
		AND ($5 = '' OR school_year = $5)
		AND ($6 = '' OR has_answer = ($6 = 'true'))
		AND ($7 = '' OR file_format = upper($7))`
	args := []interface{}{q, level, subject, documentType, schoolYear, hasAnswerStr, format}

	var total int
	if err := tx.QueryRow(c.Context(), "SELECT COUNT(*) FROM documents "+where, args...).Scan(&total); err != nil {
		return nil, apperrors.ErrInternal
	}

	orderBy := "documents.created_at DESC"
	switch sort {
	case "most_downloaded":
		orderBy = "documents.download_count DESC"
	case "rating":
		orderBy = "documents.rating_avg DESC, documents.rating_count DESC"
	case "relevance":
		if q != "" {
			orderBy = "ts_rank(documents.search_vector, websearch_to_tsquery('simple', $1)) DESC"
		}
	}

	// Cần JOIN taxonomy_nodes 2 lần (category + subject) để trả tên hiển thị cùng mỗi item (bug
	// report "Vấn đề 1"). documents và taxonomy_nodes trùng tên cột id/slug/created_at nên dùng 1
	// danh sách cột riêng, luôn qua tiền tố "documents." — KHÔNG tái dùng documentColumns dùng
	// chung cho fetchDocumentBySlug/fetchDocumentByID (các hàm đó không JOIN, không có nguy cơ
	// đụng cột).
	const searchListingColumns = `documents.id, documents.slug, documents.title, documents.description,
		documents.level_id, documents.subject_id, documents.document_type_id, documents.school_year,
		documents.page_count, documents.file_format, documents.has_answer, documents.r2_key,
		documents.cover_image_r2_key, documents.source_name, documents.source_url, documents.tags,
		documents.source, documents.status, documents.copyright_risk, documents.uploader_id,
		documents.download_count, documents.view_count, documents.rating_avg, documents.rating_count,
		documents.takedown, documents.published_at, documents.created_at, documents.updated_at,
		cat.name, subj.name`

	rows, err := tx.Query(c.Context(), fmt.Sprintf(
		`SELECT %s FROM documents
			LEFT JOIN taxonomy_nodes cat ON cat.id = documents.level_id
			LEFT JOIN taxonomy_nodes subj ON subj.id = documents.subject_id
			%s ORDER BY %s LIMIT %d OFFSET %d`,
		searchListingColumns, where, orderBy, pageSize, (page-1)*pageSize), args...)
	if err != nil {
		return nil, apperrors.ErrInternal
	}
	defer rows.Close()

	items := []map[string]interface{}{}
	for rows.Next() {
		var d documentRecord
		var categoryName, subjectName *string
		if err := rows.Scan(&d.id, &d.slug, &d.title, &d.description, &d.levelID, &d.subjectID, &d.documentTypeID,
			&d.schoolYear, &d.pageCount, &d.fileFormat, &d.hasAnswer, &d.r2Key, &d.coverImageR2Key, &d.sourceName,
			&d.sourceURL, &d.tags, &d.source, &d.status, &d.copyrightRisk, &d.uploaderID, &d.downloadCount,
			&d.viewCount, &d.ratingAvg, &d.ratingCount, &d.takedown, &d.publishedAt, &d.createdAt, &d.updatedAt,
			&categoryName, &subjectName); err != nil {
			return nil, apperrors.ErrInternal
		}
		items = append(items, documentSearchItem(c, tx, &d, categoryName, subjectName))
	}
	return map[string]interface{}{"total": total, "page": page, "items": items}, nil
}

func fetchDocumentBySlug(ctx context.Context, tx pgx.Tx, slug string) (*documentRecord, error) {
	row := tx.QueryRow(ctx, "SELECT "+documentColumns+" FROM documents WHERE slug = $1", slug)
	return scanDocument(row)
}

func fetchDocumentByID(ctx context.Context, tx pgx.Tx, id string) (*documentRecord, error) {
	row := tx.QueryRow(ctx, "SELECT "+documentColumns+" FROM documents WHERE id = $1", id)
	return scanDocument(row)
}

func handleGetDocumentDetail(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	slug := workspaces.PathParam(c, "slug")
	d, err := fetchDocumentBySlug(c.Context(), tx, slug)
	if err != nil || d.status != docStatusPublished {
		return nil, apperrors.New(404, "TRAM_DOCUMENT_NOT_FOUND", "Không tìm thấy tài liệu.")
	}
	if _, err := tx.Exec(c.Context(), `UPDATE documents SET view_count = view_count + 1 WHERE id = $1`, d.id); err != nil {
		return nil, apperrors.ErrInternal
	}
	d.viewCount++
	return documentDetailItem(c, tx, d), nil
}

func handleGetRelatedDocuments(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	id := workspaces.PathParam(c, "id")
	d, err := fetchDocumentByID(c.Context(), tx, id)
	if err != nil {
		return nil, apperrors.New(404, "TRAM_DOCUMENT_NOT_FOUND", "Không tìm thấy tài liệu.")
	}

	rows, qerr := tx.Query(c.Context(), `
		SELECT id, slug, title FROM documents
		WHERE status = 'published' AND id != $1 AND (subject_id = $2 OR document_type_id = $3)
		ORDER BY download_count DESC LIMIT 8`, d.id, d.subjectID, d.documentTypeID)
	if qerr != nil {
		return nil, apperrors.ErrInternal
	}
	defer rows.Close()

	items := []map[string]interface{}{}
	for rows.Next() {
		var rid, rslug, rtitle string
		if err := rows.Scan(&rid, &rslug, &rtitle); err != nil {
			return nil, apperrors.ErrInternal
		}
		items = append(items, map[string]interface{}{"id": rid, "slug": rslug, "title": rtitle})
	}
	return map[string]interface{}{"items": items}, nil
}

func handleDownloadDocument(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	id := workspaces.PathParam(c, "id")
	d, err := fetchDocumentByID(c.Context(), tx, id)
	if err != nil || d.status != docStatusPublished {
		return nil, apperrors.New(404, "TRAM_DOCUMENT_NOT_FOUND", "Không tìm thấy tài liệu.")
	}
	if d.takedown {
		return nil, apperrors.New(410, "TRAM_DOCUMENT_TAKEDOWN", "Tài liệu này đã ngừng cung cấp.")
	}

	store := workspaces.Storage()
	if store == nil {
		return nil, apperrors.ErrInternal
	}
	set, serr := store.LoadTx(c.Context(), tx)
	if serr != nil {
		return nil, apperrors.ErrInternal
	}
	const expiresIn = 300 * time.Second
	url, perr := storage.PresignGetObject(c.Context(), set, d.r2Key, expiresIn)
	if perr != nil {
		return nil, apperrors.ErrInternal
	}

	if _, err := tx.Exec(c.Context(), `UPDATE documents SET download_count = download_count + 1 WHERE id = $1`, d.id); err != nil {
		return nil, apperrors.ErrInternal
	}
	return map[string]interface{}{"download_url": url, "expires_in": 300}, nil
}
