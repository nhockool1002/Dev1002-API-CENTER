// Package chungkhoa247 (portfolio.go) — API 3/4: POST_PORTFOLIO_PRICE_UPDATE,
// GET_PORTFOLIO_HOLDINGS. Dòng gốc (symbol/shares/cost_basis_total) do đội dev thêm thủ
// công vào DB — 2 API này KHÔNG thêm/sửa holdings, chỉ ghi đè giá/history/forecast và đọc.
package chungkhoa247

import (
	"encoding/json"
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/jackc/pgx/v5"

	apperrors "dev1002-api-center/core-api/internal/errors"
	"dev1002-api-center/core-api/internal/workspaces"
)

const portfolioForecastDays = 14

var (
	errSymbolNotInHoldings = apperrors.New(404, "CK_SYMBOL_NOT_IN_HOLDINGS", "Mã này chưa có trong danh mục sở hữu.")
	errInvalidForecast     = apperrors.New(422, "CK_INVALID_FORECAST", "Dữ liệu dự đoán không hợp lệ.")
)

func init() {
	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "POST_PORTFOLIO_PRICE_UPDATE", HTTPMethod: "POST", RoutePath: "/portfolio/price-update",
		Description: "Mỗi giờ, ghi đè giá hiện tại + toàn bộ history (~45 ngày)/forecast (14 ngày tiếp theo) của 1 mã đang có trong danh mục sở hữu.",
		AuthLevel:   "APP_SIGN",
		RequestSchema: []workspaces.ParamSpec{
			{Name: "symbol", In: "body", Type: "string", Required: true, Description: "Mã CP đang nắm giữ (phải đã tồn tại trong holdings)."},
			{Name: "current_price", In: "body", Type: "number", Required: true},
			{Name: "history", In: "body", Type: "array", Required: true, Description: "[{date,price}] tăng dần theo thời gian."},
			{Name: "forecast", In: "body", Type: "array", Required: true, Description: "[{date,price}] đúng 14 phần tử, nối tiếp ngày cuối của history."},
		},
		SuccessSample: map[string]interface{}{"symbol": "KBC", "updated_at": "2026-12-09T14:00:03+07:00"},
		BusinessErrors: []workspaces.BusinessError{
			{Code: "CK_SYMBOL_NOT_IN_HOLDINGS", HTTPStatus: 404, Message: "Mã này chưa có trong danh mục sở hữu."},
			{Code: "CK_INVALID_FORECAST", HTTPStatus: 422, Message: "Dữ liệu dự đoán không hợp lệ."},
		},
		Changelog: []workspaces.ChangelogEntry{{Version: "1.0.0", Date: "2026-12-09", Note: "Khởi tạo API cập nhật giá danh mục sở hữu."}},
		Handler:   handlePortfolioPriceUpdate,
	})

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "GET_PORTFOLIO_HOLDINGS", HTTPMethod: "GET", RoutePath: "/portfolio/holdings",
		Description: "Lấy toàn bộ danh mục sở hữu, join với giá/history/forecast mới nhất.",
		AuthLevel:   "APP_SIGN",
		SuccessSample: map[string]interface{}{"holdings": []interface{}{
			map[string]interface{}{
				"symbol": "KBC", "name": "Kinh Bac City", "sector": "Bất động sản",
				"shares": 200, "cost_basis_total": 5655650, "current_price": 60898,
				"history":  []interface{}{map[string]interface{}{"date": "2026-10-26", "price": 28900}},
				"forecast": []interface{}{map[string]interface{}{"date": "2026-12-10", "price": 61200}},
			},
		}},
		Changelog: []workspaces.ChangelogEntry{{Version: "1.0.0", Date: "2026-12-09", Note: "Khởi tạo API lấy danh mục sở hữu."}},
		Handler:   handleGetHoldings,
	})
}

// validatePortfolioForecast kiểm tra forecast đúng 14 phần tử, mỗi phần tử có price số và
// date nối tiếp đúng từng ngày kể từ ngày cuối của history (date cuối history + 1 ngày, rồi
// +1 ngày liên tiếp cho từng phần tử forecast tiếp theo).
func validatePortfolioForecast(historyRaw, forecastRaw []interface{}) bool {
	if len(forecastRaw) != portfolioForecastDays || len(historyRaw) == 0 {
		return false
	}
	lastHistory, ok := historyRaw[len(historyRaw)-1].(map[string]interface{})
	if !ok {
		return false
	}
	lastDateStr, _ := lastHistory["date"].(string)
	lastDate, perr := time.Parse("2006-01-02", lastDateStr)
	if perr != nil {
		return false
	}

	expected := lastDate.AddDate(0, 0, 1)
	for _, raw := range forecastRaw {
		fm, ok := raw.(map[string]interface{})
		if !ok {
			return false
		}
		if _, ok := fm["price"].(float64); !ok {
			return false
		}
		dateStr, _ := fm["date"].(string)
		d, perr := time.Parse("2006-01-02", dateStr)
		if perr != nil || !d.Equal(expected) {
			return false
		}
		expected = expected.AddDate(0, 0, 1)
	}
	return true
}

func handlePortfolioPriceUpdate(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	symbol := strings.ToUpper(strings.TrimSpace(stringField(body, "symbol")))
	currentPrice, _ := numberField(body, "current_price")
	historyRaw := jsonArrayField(body, "history")
	forecastRaw := jsonArrayField(body, "forecast")

	if !validatePortfolioForecast(historyRaw, forecastRaw) {
		return nil, errInvalidForecast
	}

	historyJSON, err := json.Marshal(historyRaw)
	if err != nil {
		return nil, apperrors.ErrInternal
	}
	forecastJSON, err := json.Marshal(forecastRaw)
	if err != nil {
		return nil, apperrors.ErrInternal
	}

	tag, err := tx.Exec(c.Context(), `
		UPDATE portfolio_holdings SET current_price = $1, price_history = $2, price_forecast = $3, updated_at = NOW()
		WHERE symbol = $4`, currentPrice, historyJSON, forecastJSON, symbol)
	if err != nil {
		return nil, apperrors.ErrInternal
	}
	if tag.RowsAffected() == 0 {
		return nil, errSymbolNotInHoldings
	}

	return map[string]interface{}{
		"symbol":     symbol,
		"updated_at": time.Now().UTC().Format(time.RFC3339),
	}, nil
}

func handleGetHoldings(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	rows, err := tx.Query(c.Context(), `
		SELECT symbol, name, sector, shares, cost_basis_total, current_price, price_history, price_forecast
		FROM portfolio_holdings ORDER BY symbol`)
	if err != nil {
		return nil, apperrors.ErrInternal
	}
	defer rows.Close()

	holdings := []map[string]interface{}{}
	for rows.Next() {
		var symbol, name, sector string
		var shares, costBasisTotal float64
		var currentPrice *float64
		var historyRaw, forecastRaw []byte
		if err := rows.Scan(&symbol, &name, &sector, &shares, &costBasisTotal, &currentPrice, &historyRaw, &forecastRaw); err != nil {
			return nil, apperrors.ErrInternal
		}
		var history, forecast interface{}
		_ = json.Unmarshal(historyRaw, &history)
		_ = json.Unmarshal(forecastRaw, &forecast)

		holdings = append(holdings, map[string]interface{}{
			"symbol":           symbol,
			"name":             name,
			"sector":           sector,
			"shares":           shares,
			"cost_basis_total": costBasisTotal,
			"current_price":    currentPrice,
			"history":          history,
			"forecast":         forecast,
		})
	}
	if err := rows.Err(); err != nil {
		return nil, apperrors.ErrInternal
	}

	return map[string]interface{}{"holdings": holdings}, nil
}
