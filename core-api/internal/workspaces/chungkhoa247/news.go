// Package chungkhoa247 (news.go) — API 7/8: POST_NEWS_DIGEST, GET_NEWS_LATEST.
// Thêm mới (không ghi đè), bỏ qua url trùng, tự giữ lại N tin gần nhất.
package chungkhoa247

import (
	"regexp"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/jackc/pgx/v5"

	apperrors "dev1002-api-center/core-api/internal/errors"
	"dev1002-api-center/core-api/internal/workspaces"
)

// maxNewsItemsKept là N trong "backend tự giữ lại N tin gần nhất" (order format không chốt
// số cụ thể) — 500 tin đủ cho vài tháng tần suất tổng hợp theo giờ, tránh phình bảng vô hạn.
const maxNewsItemsKept = 500

var (
	errInvalidNewsURL   = apperrors.New(422, "CK_INVALID_NEWS_URL", "url không hợp lệ.")
	errEmptyNewsItems   = apperrors.New(422, "CK_EMPTY_NEWS_ITEMS", "Danh sách tin tức trống.")
	errInvalidNewsItem  = apperrors.New(422, "CK_INVALID_NEWS_ITEM", "Dữ liệu tin tức không hợp lệ.")
	newsURLSchemeRegexp = regexp.MustCompile(`^https?://`)
)

func init() {
	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "POST_NEWS_DIGEST", HTTPMethod: "POST", RoutePath: "/news/digest",
		Description: "Thêm tin tức chứng khoán mới tổng hợp được (không ghi đè, bỏ qua url đã tồn tại).",
		AuthLevel:   "APP_SIGN",
		RequestSchema: []workspaces.ParamSpec{
			{Name: "items", In: "body", Type: "array", Required: true, Description: "[{title,source,url,summary?,published_at}]."},
		},
		SuccessSample: map[string]interface{}{"inserted": 5},
		BusinessErrors: []workspaces.BusinessError{
			{Code: "CK_INVALID_NEWS_URL", HTTPStatus: 422, Message: "url không hợp lệ."},
		},
		Changelog: []workspaces.ChangelogEntry{{Version: "1.0.0", Date: "2026-12-09", Note: "Khởi tạo API thêm tin tức."}},
		Handler:   handlePostNewsDigest,
	})

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "GET_NEWS_LATEST", HTTPMethod: "GET", RoutePath: "/news/latest",
		Description: "Lấy tin tức mới nhất, giới hạn theo `limit` (mặc định 20).",
		AuthLevel:   "APP_SIGN",
		RequestSchema: []workspaces.ParamSpec{
			{Name: "limit", In: "query", Type: "number", Description: "Số tin tối đa trả về, mặc định 20."},
		},
		SuccessSample: map[string]interface{}{"items": []interface{}{}},
		Changelog:     []workspaces.ChangelogEntry{{Version: "1.0.0", Date: "2026-12-09", Note: "Khởi tạo API lấy tin tức mới nhất."}},
		Handler:       handleGetNewsLatest,
	})
}

func handlePostNewsDigest(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	itemsRaw := jsonArrayField(body, "items")
	if len(itemsRaw) == 0 {
		return nil, errEmptyNewsItems
	}

	inserted := 0
	for _, raw := range itemsRaw {
		m, ok := raw.(map[string]interface{})
		if !ok {
			return nil, errInvalidNewsItem
		}
		title := stringField(m, "title")
		source := stringField(m, "source")
		url := stringField(m, "url")
		summary := stringField(m, "summary")
		publishedAtStr := stringField(m, "published_at")

		if title == "" || source == "" || publishedAtStr == "" {
			return nil, errInvalidNewsItem
		}
		if !newsURLSchemeRegexp.MatchString(url) {
			return nil, errInvalidNewsURL
		}
		publishedAt, perr := time.Parse(time.RFC3339, publishedAtStr)
		if perr != nil {
			return nil, errInvalidNewsItem
		}

		tag, err := tx.Exec(c.Context(), `
			INSERT INTO news_items (title, source, url, summary, published_at) VALUES ($1,$2,$3,$4,$5)
			ON CONFLICT (url) DO NOTHING`, title, source, url, nullableString(summary), publishedAt)
		if err != nil {
			return nil, apperrors.ErrInternal
		}
		if tag.RowsAffected() > 0 {
			inserted++
		}
	}

	if _, err := tx.Exec(c.Context(), `
		DELETE FROM news_items WHERE id NOT IN (
			SELECT id FROM news_items ORDER BY published_at DESC LIMIT $1
		)`, maxNewsItemsKept); err != nil {
		return nil, apperrors.ErrInternal
	}

	return map[string]interface{}{"inserted": inserted}, nil
}

func handleGetNewsLatest(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	limit := c.QueryInt("limit", 20)
	if limit <= 0 {
		limit = 20
	}
	if limit > maxNewsItemsKept {
		limit = maxNewsItemsKept
	}

	rows, err := tx.Query(c.Context(), `
		SELECT title, source, url, COALESCE(summary, ''), published_at
		FROM news_items ORDER BY published_at DESC LIMIT $1`, limit)
	if err != nil {
		return nil, apperrors.ErrInternal
	}
	defer rows.Close()

	items := []map[string]interface{}{}
	for rows.Next() {
		var title, source, url, summary string
		var publishedAt time.Time
		if err := rows.Scan(&title, &source, &url, &summary, &publishedAt); err != nil {
			return nil, apperrors.ErrInternal
		}
		items = append(items, map[string]interface{}{
			"title":        title,
			"source":       source,
			"url":          url,
			"summary":      summary,
			"published_at": publishedAt.Format(time.RFC3339),
		})
	}
	if err := rows.Err(); err != nil {
		return nil, apperrors.ErrInternal
	}

	return map[string]interface{}{"items": items}, nil
}
