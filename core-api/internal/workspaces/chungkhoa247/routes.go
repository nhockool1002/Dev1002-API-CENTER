// Package chungkhoa247 khai báo toàn bộ 8 API cho ứng dụng Chứng Khoán 247 — theo đúng
// "Order Format — Yêu Cầu Phát Triển API Mới" (2026-12-09), bản ĐẦY ĐỦ thay thế 2 order
// format cũ (POST_VN30_HOURLY_SNAPSHOT/GET_VN30_LATEST_SNAPSHOT — 2 API đó CHƯA từng được
// code/đăng ký trong repo này nên không có gì để giữ backward-compat).
//
// Ứng dụng cá nhân 1 người dùng, không có hệ thống đăng nhập nhiều user — cả 8 API đều
// dùng AuthLevel "APP_SIGN" (không cần User JWT). Phía ghi (POST) chỉ nên được gọi bởi
// tiến trình tự động sở hữu App Secret riêng của app này (Claude Scheduled Task), phía đọc
// (GET) công khai cho Frontend.
package chungkhoa247

import (
	"dev1002-api-center/core-api/internal/workspaces"
)

const appCode = "chungkhoa247"

func init() {
	workspaces.RegisterMigration(appCode, `
		-- API 1/2 — Market Snapshot: mỗi giờ 1 dòng, giữ lịch sử (không ghi đè), toàn bộ mảng
		-- stocks[] lưu nguyên dạng JSONB (đọc lại/filter theo sector ngay trong Go, không cần
		-- chuẩn hoá ra bảng riêng vì chỉ dùng để trả nguyên cho Frontend vẽ Heatmap).
		CREATE TABLE IF NOT EXISTS market_snapshots (
			id            UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			snapshot_time TIMESTAMPTZ NOT NULL UNIQUE,
			stock_count   INT NOT NULL,
			stocks        JSONB NOT NULL,
			created_at    TIMESTAMPTZ NOT NULL DEFAULT NOW()
		);
		CREATE INDEX IF NOT EXISTS market_snapshots_time_idx ON market_snapshots (snapshot_time DESC);

		-- API 3/4 — Danh mục sở hữu: dòng gốc (symbol/name/sector/shares/cost_basis_total) do
		-- đội dev thêm thủ công (chưa có API riêng — xem Ghi chú chung order format); giá/
		-- history/forecast do API 3 GHI ĐÈ mỗi giờ.
		CREATE TABLE IF NOT EXISTS portfolio_holdings (
			symbol           VARCHAR(10) PRIMARY KEY,
			name             VARCHAR(255) NOT NULL,
			sector           VARCHAR(100) NOT NULL,
			shares           NUMERIC NOT NULL,
			cost_basis_total NUMERIC NOT NULL,
			current_price    NUMERIC,
			price_history    JSONB NOT NULL DEFAULT '[]'::jsonb,
			price_forecast   JSONB NOT NULL DEFAULT '[]'::jsonb,
			updated_at       TIMESTAMPTZ,
			created_at       TIMESTAMPTZ NOT NULL DEFAULT NOW()
		);

		-- API 5/6 — Top Picks: ghi đè theo horizon (không giữ lịch sử), đúng 1 dòng/horizon.
		CREATE TABLE IF NOT EXISTS top_picks (
			horizon      VARCHAR(10) PRIMARY KEY,
			generated_at TIMESTAMPTZ NOT NULL,
			picks        JSONB NOT NULL,
			updated_at   TIMESTAMPTZ NOT NULL DEFAULT NOW()
		);

		-- API 7/8 — Tin tức: thêm mới, bỏ qua url trùng (UNIQUE), tự giữ lại N tin gần nhất
		-- (xem trimNewsItems ở news.go).
		CREATE TABLE IF NOT EXISTS news_items (
			id           UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			title        VARCHAR(500) NOT NULL,
			source       VARCHAR(100) NOT NULL,
			url          VARCHAR(1000) NOT NULL UNIQUE,
			summary      TEXT,
			published_at TIMESTAMPTZ NOT NULL,
			created_at   TIMESTAMPTZ NOT NULL DEFAULT NOW()
		);
		CREATE INDEX IF NOT EXISTS news_items_published_idx ON news_items (published_at DESC);
	`)
}

// --- Helpers dùng chung giữa các file của package này ---

func stringField(body map[string]interface{}, key string) string {
	s, _ := body[key].(string)
	return s
}

func numberField(body map[string]interface{}, key string) (float64, bool) {
	n, ok := body[key].(float64)
	return n, ok
}

func nullableString(s string) interface{} {
	if s == "" {
		return nil
	}
	return s
}

// jsonArrayField đọc 1 trường body là mảng JSON ([]interface{}) — trả mảng rỗng nếu thiếu/
// sai kiểu (ValidateBody đã chặn required ở Dispatch, hàm này chỉ dùng cho field không bắt
// buộc hoặc đã được handler tự kiểm tra kiểu ngay sau khi gọi).
func jsonArrayField(body map[string]interface{}, key string) []interface{} {
	arr, _ := body[key].([]interface{})
	return arr
}
