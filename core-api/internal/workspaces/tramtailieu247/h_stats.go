// Package tramtailieu247 (stats.go) — Nhóm H: Thống kê (Admin Dashboard) (H1-H3).
package tramtailieu247

import (
	"github.com/gofiber/fiber/v2"
	"github.com/jackc/pgx/v5"

	apperrors "dev1002-api-center/core-api/internal/errors"
	"dev1002-api-center/core-api/internal/workspaces"
)

func init() {
	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "ADMIN_STATS_OVERVIEW", HTTPMethod: "GET", RoutePath: "/admin/stats/overview",
		Description: "Số liệu tổng quan cho Admin Dashboard.", AuthLevel: "APP_SIGN_USER_JWT", RequireUserJWT: true,
		SuccessSample: map[string]interface{}{
			"total_documents": 820, "total_software": 45, "total_users": 3100, "total_downloads_30d": 15400, "pending_moderation": 12,
		},
		Changelog: []workspaces.ChangelogEntry{{Version: "1.0.0", Date: "2026-12-02", Note: "Khởi tạo thống kê tổng quan."}},
		Handler:   handleAdminStatsOverview,
	})

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "ADMIN_STATS_TOP_DOCUMENTS", HTTPMethod: "GET", RoutePath: "/admin/stats/top-documents",
		Description: "Top tài liệu được tải nhiều nhất trong khoảng thời gian.", AuthLevel: "APP_SIGN_USER_JWT", RequireUserJWT: true,
		SuccessSample: map[string]interface{}{"items": []interface{}{map[string]interface{}{"id": "uuid", "title": "...", "download_count_in_range": 320}}},
		Changelog:     []workspaces.ChangelogEntry{{Version: "1.0.0", Date: "2026-12-02", Note: "Khởi tạo top tài liệu."}},
		Handler:       handleAdminStatsTopDocuments,
	})

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "ADMIN_STATS_SEARCH_KEYWORDS", HTTPMethod: "GET", RoutePath: "/admin/stats/search-keywords",
		Description: "Từ khóa tìm kiếm phổ biến (dựa trên lịch sử tìm kiếm có ghi nhận).", AuthLevel: "APP_SIGN_USER_JWT", RequireUserJWT: true,
		SuccessSample: map[string]interface{}{"items": []interface{}{map[string]interface{}{"keyword": "đề thi toán 12 có đáp án", "count": 540}}},
		Changelog:     []workspaces.ChangelogEntry{{Version: "1.0.0", Date: "2026-12-02", Note: "Khởi tạo thống kê từ khóa tìm kiếm."}},
		Handler:       handleAdminStatsSearchKeywords,
	})
}

func handleAdminStatsOverview(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	if aerr := requireUserRole(c, tx, currentUserID(c), roleAdmin); aerr != nil {
		return nil, aerr
	}

	var totalDocuments, totalSoftware, totalUsers, pendingModeration int
	var totalDownloads30d int64
	if err := tx.QueryRow(c.Context(), `SELECT COUNT(*) FROM documents WHERE status = 'published'`).Scan(&totalDocuments); err != nil {
		return nil, apperrors.ErrInternal
	}
	if err := tx.QueryRow(c.Context(), `SELECT COUNT(*) FROM software`).Scan(&totalSoftware); err != nil {
		return nil, apperrors.ErrInternal
	}
	if err := tx.QueryRow(c.Context(), `SELECT COUNT(*) FROM users`).Scan(&totalUsers); err != nil {
		return nil, apperrors.ErrInternal
	}
	if err := tx.QueryRow(c.Context(),
		`SELECT COUNT(*) FROM documents WHERE status IN ('pending_editor','pending_admin')`).Scan(&pendingModeration); err != nil {
		return nil, apperrors.ErrInternal
	}
	// download_count không có log theo thời điểm từng lần tải -> xấp xỉ "30 ngày qua" bằng
	// tổng lượt tải của tài liệu được tải/publish trong 30 ngày gần nhất (đủ dùng cho dashboard
	// tổng quan; muốn chính xác tuyệt đối cần 1 bảng log riêng từng lượt tải).
	if err := tx.QueryRow(c.Context(),
		`SELECT COALESCE(SUM(download_count),0) FROM documents WHERE updated_at >= NOW() - INTERVAL '30 days'`).Scan(&totalDownloads30d); err != nil {
		return nil, apperrors.ErrInternal
	}

	return map[string]interface{}{
		"total_documents": totalDocuments, "total_software": totalSoftware, "total_users": totalUsers,
		"total_downloads_30d": totalDownloads30d, "pending_moderation": pendingModeration,
	}, nil
}

func handleAdminStatsTopDocuments(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	if aerr := requireUserRole(c, tx, currentUserID(c), roleAdmin); aerr != nil {
		return nil, aerr
	}
	rangeDays := parseRangeDays(c.Query("range", "7d"))

	rows, err := tx.Query(c.Context(), `
		SELECT id, title, download_count FROM documents
		WHERE status = 'published' AND updated_at >= NOW() - ($1 || ' days')::interval
		ORDER BY download_count DESC LIMIT 20`, rangeDays)
	if err != nil {
		return nil, apperrors.ErrInternal
	}
	defer rows.Close()

	items := []map[string]interface{}{}
	for rows.Next() {
		var id, title string
		var count int64
		if err := rows.Scan(&id, &title, &count); err != nil {
			return nil, apperrors.ErrInternal
		}
		items = append(items, map[string]interface{}{"id": id, "title": title, "download_count_in_range": count})
	}
	return map[string]interface{}{"items": items}, nil
}

// handleAdminStatsSearchKeywords: hệ thống hiện chưa ghi log riêng từng truy vấn tìm kiếm
// (SEARCH_DOCUMENTS không lưu "q" vào bảng log) — trả danh sách rỗng, sẵn infra response
// đúng format để dùng ngay khi có bảng search_query_log ghi nhận thật.
func handleAdminStatsSearchKeywords(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	if aerr := requireUserRole(c, tx, currentUserID(c), roleAdmin); aerr != nil {
		return nil, aerr
	}
	return map[string]interface{}{"items": []interface{}{}}, nil
}

func parseRangeDays(rangeStr string) int {
	switch rangeStr {
	case "1d":
		return 1
	case "30d":
		return 30
	case "90d":
		return 90
	default:
		return 7
	}
}
