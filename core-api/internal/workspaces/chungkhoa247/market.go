// Package chungkhoa247 (market.go) — API 1/2: POST_MARKET_HOURLY_SNAPSHOT,
// GET_MARKET_LATEST_SNAPSHOT (toàn bộ mã HOSE/HNX/UPCOM, dùng vẽ Heatmap Frontend).
package chungkhoa247

import (
	"encoding/json"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/jackc/pgx/v5"

	apperrors "dev1002-api-center/core-api/internal/errors"
	"dev1002-api-center/core-api/internal/workspaces"
)

var validStockStates = map[string]bool{"tang": true, "giam": true, "tran": true, "san": true, "dung": true}

var (
	errEmptyStocks       = apperrors.New(422, "CK_EMPTY_STOCKS", "Danh sách cổ phiếu trống.")
	errDuplicateSnapshot = apperrors.New(409, "CK_DUPLICATE_SNAPSHOT", "Snapshot cho thời điểm này đã tồn tại.")
	errInvalidStockState = apperrors.New(422, "CK_INVALID_STOCK_STATE", "Giá trị state không hợp lệ.")
)

func init() {
	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "POST_MARKET_HOURLY_SNAPSHOT", HTTPMethod: "POST", RoutePath: "/market/snapshot",
		Description: "Mỗi giờ trong phiên giao dịch, lưu snapshot giá TOÀN BỘ mã HOSE/HNX/UPCOM (không giới hạn VN30), giữ lịch sử (không ghi đè). Dùng để vẽ Heatmap Frontend.",
		AuthLevel:   "APP_SIGN",
		RequestSchema: []workspaces.ParamSpec{
			{Name: "timestamp", In: "body", Type: "string", Required: true, Description: "Thời điểm snapshot (ISO 8601)."},
			{Name: "stocks", In: "body", Type: "array", Required: true, Description: `Toàn bộ mã trong snapshot: {symbol,name,sector,price,change_percent,state,volume,market_cap}.`},
		},
		SuccessSample: map[string]interface{}{"snapshot_id": "a1b2c3d4-...", "timestamp": "2026-12-09T14:00:00+07:00", "stock_count": 1620},
		BusinessErrors: []workspaces.BusinessError{
			{Code: "CK_EMPTY_STOCKS", HTTPStatus: 422, Message: "Danh sách cổ phiếu trống."},
			{Code: "CK_DUPLICATE_SNAPSHOT", HTTPStatus: 409, Message: "Snapshot cho thời điểm này đã tồn tại."},
			{Code: "CK_INVALID_STOCK_STATE", HTTPStatus: 422, Message: "Giá trị state không hợp lệ."},
		},
		Changelog: []workspaces.ChangelogEntry{{Version: "1.0.0", Date: "2026-12-09", Note: "Khởi tạo API lưu snapshot thị trường."}},
		Handler:   handlePostMarketSnapshot,
	})

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "GET_MARKET_LATEST_SNAPSHOT", HTTPMethod: "GET", RoutePath: "/market/latest",
		Description: "Lấy snapshot thị trường mới nhất, lọc theo ngành (sector) tuỳ chọn; hỗ trợ polling bằng `after` (Web Push).",
		AuthLevel:   "APP_SIGN",
		RequestSchema: []workspaces.ParamSpec{
			{Name: "sector", In: "query", Type: "string", Description: "Chỉ trả các mã thuộc ngành này; bỏ qua = tất cả."},
			{Name: "after", In: "query", Type: "string", Description: "ISO 8601 — chỉ trả nếu có snapshot mới hơn thời điểm này."},
		},
		SuccessSample: map[string]interface{}{"timestamp": "2026-12-09T14:00:00+07:00", "stocks": []interface{}{}},
		Changelog:     []workspaces.ChangelogEntry{{Version: "1.0.0", Date: "2026-12-09", Note: "Khởi tạo API lấy snapshot mới nhất."}},
		Handler:       handleGetMarketLatest,
	})
}

func handlePostMarketSnapshot(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	tsStr := stringField(body, "timestamp")
	ts, perr := time.Parse(time.RFC3339, tsStr)
	if perr != nil {
		return nil, apperrors.New(422, "CK_INVALID_TIMESTAMP", "Thời điểm snapshot (timestamp) không hợp lệ.")
	}

	stocksRaw := jsonArrayField(body, "stocks")
	if len(stocksRaw) == 0 {
		return nil, errEmptyStocks
	}

	stocks := make([]map[string]interface{}, 0, len(stocksRaw))
	for _, raw := range stocksRaw {
		m, ok := raw.(map[string]interface{})
		if !ok {
			return nil, errEmptyStocks
		}
		state, _ := m["state"].(string)
		if !validStockStates[state] {
			return nil, errInvalidStockState
		}
		stocks = append(stocks, m)
	}

	stocksJSON, err := json.Marshal(stocks)
	if err != nil {
		return nil, apperrors.ErrInternal
	}

	var snapshotID string
	row := tx.QueryRow(c.Context(), `
		INSERT INTO market_snapshots (snapshot_time, stock_count, stocks) VALUES ($1,$2,$3)
		RETURNING id`, ts, len(stocks), stocksJSON)
	if err := row.Scan(&snapshotID); err != nil {
		if workspaces.IsUniqueViolation(err) {
			return nil, errDuplicateSnapshot
		}
		return nil, apperrors.ErrInternal
	}

	return map[string]interface{}{
		"snapshot_id": snapshotID,
		"timestamp":   ts.Format(time.RFC3339),
		"stock_count": len(stocks),
	}, nil
}

func handleGetMarketLatest(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	sector := c.Query("sector")
	afterStr := c.Query("after")

	var snapshotTime time.Time
	var stocksRaw []byte
	row := tx.QueryRow(c.Context(), `SELECT snapshot_time, stocks FROM market_snapshots ORDER BY snapshot_time DESC LIMIT 1`)
	if err := row.Scan(&snapshotTime, &stocksRaw); err != nil {
		if err == pgx.ErrNoRows {
			return nil, nil // "Chưa có dữ liệu." — data: null theo order format.
		}
		return nil, apperrors.ErrInternal
	}

	if afterStr != "" {
		if afterTime, perr := time.Parse(time.RFC3339, afterStr); perr == nil {
			if !snapshotTime.After(afterTime) {
				return nil, nil // Không có snapshot mới hơn `after`.
			}
		}
	}

	var stocks []map[string]interface{}
	if err := json.Unmarshal(stocksRaw, &stocks); err != nil {
		return nil, apperrors.ErrInternal
	}

	if sector != "" {
		filtered := make([]map[string]interface{}, 0, len(stocks))
		for _, s := range stocks {
			if sv, _ := s["sector"].(string); sv == sector {
				filtered = append(filtered, s)
			}
		}
		stocks = filtered
	}

	return map[string]interface{}{
		"timestamp": snapshotTime.Format(time.RFC3339),
		"stocks":    stocks,
	}, nil
}
