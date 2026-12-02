// Package tramtailieu247 (documents_public.go) — bảng "documents" dùng chung cho cả Nhóm C
// (truy cập công khai) và Nhóm D/E/F (quản trị/kiểm duyệt/tương tác), cùng các handler C1-C4.
package tramtailieu247

import (
	"context"
	"fmt"
	"time"

	"github.com/gofiber/fiber/v2"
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
		Description: "Full-text search + filter cho trang danh mục/kết quả tìm kiếm.", AuthLevel: "APP_SIGN",
		SuccessSample: map[string]interface{}{"total": 128, "page": 1, "items": []interface{}{map[string]interface{}{
			"id": "uuid", "slug": "/tai-lieu/thpt/toan/de-thi-toan-12-ma-115-2026", "title": "Đề thi Toán 12 mã đề 115 (2026)",
			"has_answer": true, "download_count": 540, "rating_avg": 4.6, "cover_image_url": "...",
		}}},
		Changelog: []workspaces.ChangelogEntry{{Version: "1.0.0", Date: "2026-12-02", Note: "Khởi tạo tìm kiếm tài liệu."}},
		Handler:   handleSearchDocuments,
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
func publicOrPresignedURL(ctx context.Context, key string) (string, error) {
	if key == "" {
		return "", nil
	}
	store := workspaces.Storage()
	if store == nil {
		return "", nil
	}
	set, err := store.Load(ctx)
	if err != nil {
		return "", nil
	}
	if set.PublicBaseURL != "" {
		return fmt.Sprintf("%s/%s", set.PublicBaseURL, key), nil
	}
	return storage.PresignGetObject(ctx, set, key, time.Hour)
}

func documentSearchItem(c *fiber.Ctx, d *documentRecord) map[string]interface{} {
	coverURL, _ := publicOrPresignedURL(c.Context(), strOrNilString(d.coverImageR2Key))
	return map[string]interface{}{
		"id": d.id, "slug": d.slug, "title": d.title, "has_answer": d.hasAnswer,
		"download_count": d.downloadCount, "rating_avg": d.ratingAvg, "cover_image_url": nullableString(coverURL),
	}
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

func documentDetailItem(c *fiber.Ctx, d *documentRecord) map[string]interface{} {
	coverURL, _ := publicOrPresignedURL(c.Context(), strOrNilString(d.coverImageR2Key))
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
	level := c.Query("level")
	subject := c.Query("subject")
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

	// "category" là tên tham số client THẬT SỰ dùng (web frontend, xem src/lib/api-client.ts +
	// src/app/api/documents/route.ts của repo TramTaiLieu247/web) để lọc theo Bậc học — khác với
	// "level" (slug tài liệu Order Format nội bộ, không có client nào thực sự gọi). Trước đây
	// "category" không được đọc ở đây nên bộ lọc danh mục trên trang danh sách không có tác dụng
	// (bug đã được báo cáo và xác nhận: category=THCS/THPT/... trả total/items giống hệt baseline).
	// Nhận giá trị dạng slug ("thcs") hoặc tên hiển thị ("THCS", "Tiểu học") đều được, resolve
	// sang level_id. Nếu client CHỈ ĐỊNH category nhưng không khớp Bậc học nào, trả 0 kết quả
	// (không được âm thầm bỏ qua filter — đó chính là bug).
	if level == "" {
		if category := c.Query("category"); category != "" {
			var resolvedLevelID string
			lookupErr := tx.QueryRow(c.Context(),
				`SELECT id FROM taxonomy_nodes WHERE level = 1 AND (lower(slug) = lower($1) OR name ILIKE $1) LIMIT 1`,
				category).Scan(&resolvedLevelID)
			if lookupErr == nil {
				level = resolvedLevelID
			} else {
				level = "00000000-0000-0000-0000-000000000000"
			}
		}
	}

	// "format" cùng lý do: client thật lọc theo file_format (PDF/DOCX/PPTX/XLSX) qua tên tham số
	// "format", trước đây hoàn toàn không có logic filter theo cột file_format trong WHERE —
	// bug thứ 2 cùng gốc, báo trong cùng report (format=PDF/DOCX không ảnh hưởng kết quả).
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

	orderBy := "created_at DESC"
	switch sort {
	case "most_downloaded":
		orderBy = "download_count DESC"
	case "rating":
		orderBy = "rating_avg DESC, rating_count DESC"
	case "relevance":
		if q != "" {
			orderBy = "ts_rank(search_vector, websearch_to_tsquery('simple', $1)) DESC"
		}
	}

	rows, err := tx.Query(c.Context(), fmt.Sprintf(`SELECT %s FROM documents %s ORDER BY %s LIMIT %d OFFSET %d`,
		documentColumns, where, orderBy, pageSize, (page-1)*pageSize), args...)
	if err != nil {
		return nil, apperrors.ErrInternal
	}
	defer rows.Close()

	items := []map[string]interface{}{}
	for rows.Next() {
		d, err := scanDocument(rows)
		if err != nil {
			return nil, apperrors.ErrInternal
		}
		items = append(items, documentSearchItem(c, d))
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
	return documentDetailItem(c, d), nil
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
	set, serr := store.Load(c.Context())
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
