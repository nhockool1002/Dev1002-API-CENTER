// Package gamecongthanh (shop.go) — BUY_PREMIUM_ITEM (API 12). Giá lấy từ premium_shop_items
// (admin-editable, seed-data) — KHÔNG hardcode. Trừ Kim Ngân + cộng vật phẩm vào kho premium
// trong CÙNG 1 transaction (atomic): FOR UPDATE khoá dòng ví trước khi kiểm tra đủ tiền.
package gamecongthanh

import (
	"github.com/gofiber/fiber/v2"
	"github.com/jackc/pgx/v5"

	apperrors "dev1002-api-center/core-api/internal/errors"
	"dev1002-api-center/core-api/internal/workspaces"
)

func init() {
	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "BUY_PREMIUM_ITEM", HTTPMethod: "POST", RoutePath: "/shop/premium/buy",
		Description: "Mua vật phẩm bằng Kim Ngân (batch này chỉ có identity_token, 50 Kim Ngân/cái).",
		AuthLevel:   "APP_SIGN_USER_JWT", RequireUserJWT: true,
		RequestSchema: []workspaces.ParamSpec{
			{Name: "item", In: "body", Type: "string", Required: true, MaxLength: 40},
			{Name: "quantity", In: "body", Type: "number"},
		},
		SuccessSample: map[string]interface{}{"kim_ngan": 100, "item": "identity_token", "owned": 1},
		BusinessErrors: []workspaces.BusinessError{
			{Code: "CITADEL_SHOP_INSUFFICIENT_FUNDS", HTTPStatus: 402, Message: "Không đủ Kim Ngân."},
			{Code: "CITADEL_SHOP_ITEM_NOT_FOUND", HTTPStatus: 404, Message: "Vật phẩm không tồn tại hoặc ngừng bán."},
		},
		Changelog: []workspaces.ChangelogEntry{{Version: "1.0.0", Date: "2026-12-24", Note: "Khởi tạo mua vật phẩm cao cấp."}},
		Handler:   handleBuyPremiumItem,
	})
}

// purchaseTotal: giá * số lượng — tách hàm thuần để unit test atomicity logic không cần DB.
func purchaseTotal(price int64, quantity int) int64 {
	return price * int64(quantity)
}

func canAfford(balance, total int64) bool {
	return balance >= total
}

func handleBuyPremiumItem(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	userID := currentUserID(c)
	item := stringField(body, "item")
	quantity := intFieldDefault(body, "quantity", 1)
	if quantity < 1 || quantity > 10 {
		return nil, apperrors.New(422, "VAL_INVALID_PARAMETERS", "quantity phải trong khoảng 1-10.")
	}

	var price int64
	err := tx.QueryRow(c.Context(), `SELECT price FROM premium_shop_items WHERE item = $1 AND active = true`, item).Scan(&price)
	if err != nil {
		return nil, apperrors.New(404, "CITADEL_SHOP_ITEM_NOT_FOUND", "Vật phẩm không tồn tại hoặc ngừng bán.")
	}
	total := purchaseTotal(price, quantity)

	var balance int64
	if err := tx.QueryRow(c.Context(), `SELECT kim_ngan FROM wallets WHERE user_id = $1 FOR UPDATE`, userID).Scan(&balance); err != nil {
		return nil, apperrors.ErrInternal
	}
	if !canAfford(balance, total) {
		return nil, apperrors.New(402, "CITADEL_SHOP_INSUFFICIENT_FUNDS", "Không đủ Kim Ngân.")
	}

	newBalance := balance - total
	if _, err := tx.Exec(c.Context(), `UPDATE wallets SET kim_ngan = $1, updated_at = NOW() WHERE user_id = $2`, newBalance, userID); err != nil {
		return nil, apperrors.ErrInternal
	}

	var owned int
	row := tx.QueryRow(c.Context(), `
		INSERT INTO premium_inventory (user_id, item, qty) VALUES ($1, $2, $3)
		ON CONFLICT (user_id, item) DO UPDATE SET qty = premium_inventory.qty + $3, updated_at = NOW()
		RETURNING qty`, userID, item, quantity)
	if err := row.Scan(&owned); err != nil {
		return nil, apperrors.ErrInternal
	}

	return map[string]interface{}{"kim_ngan": newBalance, "item": item, "owned": owned}, nil
}
