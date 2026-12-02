// Package tramtailieu247 (seo.go) — Nhóm J: SEO (J1).
package tramtailieu247

import (
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/jackc/pgx/v5"

	apperrors "dev1002-api-center/core-api/internal/errors"
	"dev1002-api-center/core-api/internal/workspaces"
)

func init() {
	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "GET_SEO_SITEMAP_ENTRIES", HTTPMethod: "GET", RoutePath: "/seo/sitemap-entries",
		Description: "Slug + updated_at của tài liệu/phần mềm đã published, để build sitemap.xml.", AuthLevel: "APP_SIGN",
		SuccessSample: map[string]interface{}{"total": 820, "items": []interface{}{map[string]interface{}{
			"slug": "/tai-lieu/thpt/toan/de-thi-toan-12-ma-115-2026", "updated_at": "2026-12-01T10:00:00Z",
		}}},
		Changelog: []workspaces.ChangelogEntry{{Version: "1.0.0", Date: "2026-12-02", Note: "Khởi tạo sitemap entries."}},
		Handler:   handleGetSEOSitemapEntries,
	})
}

func handleGetSEOSitemapEntries(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	entryType := c.Query("type", "document")
	page := c.QueryInt("page", 1)
	if page < 1 {
		page = 1
	}
	const pageSize = 500

	var total int
	var rows pgx.Rows
	var err error
	if entryType == "software" {
		if err = tx.QueryRow(c.Context(), `SELECT COUNT(*) FROM software`).Scan(&total); err != nil {
			return nil, apperrors.ErrInternal
		}
		rows, err = tx.Query(c.Context(), `SELECT slug, updated_at FROM software ORDER BY updated_at DESC LIMIT $1 OFFSET $2`,
			pageSize, (page-1)*pageSize)
	} else {
		if err = tx.QueryRow(c.Context(), `SELECT COUNT(*) FROM documents WHERE status = 'published'`).Scan(&total); err != nil {
			return nil, apperrors.ErrInternal
		}
		rows, err = tx.Query(c.Context(),
			`SELECT slug, updated_at FROM documents WHERE status = 'published' ORDER BY updated_at DESC LIMIT $1 OFFSET $2`,
			pageSize, (page-1)*pageSize)
	}
	if err != nil {
		return nil, apperrors.ErrInternal
	}
	defer rows.Close()

	items := []map[string]interface{}{}
	for rows.Next() {
		var slug string
		var updatedAt time.Time
		if err := rows.Scan(&slug, &updatedAt); err != nil {
			return nil, apperrors.ErrInternal
		}
		// documents.slug là 1 segment sạch (xem documentSlug, d_documents_manage.go) — ghép
		// tiền tố trang "/tai-lieu/" ở đây để sitemap vẫn trả URL đầy đủ như trước.
		// software.slug vốn đã là route riêng (không có tiền tố này), giữ nguyên.
		if entryType != "software" {
			slug = "/tai-lieu/" + slug
		}
		items = append(items, map[string]interface{}{"slug": slug, "updated_at": updatedAt})
	}
	return map[string]interface{}{"total": total, "items": items}, nil
}
