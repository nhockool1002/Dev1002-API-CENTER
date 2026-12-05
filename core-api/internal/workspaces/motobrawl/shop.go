// Package motobrawl (shop.go) — Nhóm Cửa hàng: GET_CATALOG, BUY_ITEM, SELL_ITEM, UPGRADE_ITEM
// (09, 11-13 trong motobrawl_api_orders.md). Mọi thay đổi xu đi qua 1 transaction (đã có sẵn
// qua Dispatch/WithAppSchema), khoá dòng wallets bằng SELECT...FOR UPDATE, và chống gửi trùng
// qua header "Idempotency-Key" + UNIQUE (user_id, idempotency_key) trên coin_transactions
// (mục 3 "Quy tắc xử lý cần giữ" của motobrawl_database_structure.md).
package motobrawl

import (
	"encoding/json"

	"github.com/gofiber/fiber/v2"
	"github.com/jackc/pgx/v5"

	apperrors "dev1002-api-center/core-api/internal/errors"
	"dev1002-api-center/core-api/internal/workspaces"
)

var (
	errItemNotFound       = apperrors.New(404, "MOTO_SHOP_ITEM_NOT_FOUND", "Vật phẩm không tồn tại.")
	errInsufficientCoins  = apperrors.New(402, "MOTO_SHOP_INSUFFICIENT_COINS", "Không đủ xu.")
	errItemNotPurchasable = apperrors.New(409, "MOTO_SHOP_NOT_PURCHASABLE", "Vật phẩm này không thể mua trực tiếp, chỉ nhận qua quà tặng/sự kiện.")
)

func init() {
	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "GET_CATALOG", HTTPMethod: "GET", RoutePath: "/shop/items",
		Description: "Lấy danh mục vật phẩm cửa hàng (giá/tồn kho do máy chủ quyết định).",
		AuthLevel:   "APP_SIGN",
		RequestSchema: []workspaces.ParamSpec{
			{Name: "type", In: "query", Type: "string", Enum: []string{"bike", "char", "weapon", "gear", "supply", "upgrade", "paint", "suit", "dash"}},
		},
		SuccessSample: map[string]interface{}{"items": []interface{}{
			map[string]interface{}{"item_code": "m_sr", "type": "bike", "name": "Sport SR1000", "price": 50000000, "sell_price": 25000000, "stackable": false, "max_level": 0, "stock": nil, "active": true, "purchasable": true},
		}},
		Changelog: []workspaces.ChangelogEntry{
			{Version: "1.0.0", Date: "2026-12-05", Note: "Khởi tạo danh mục cửa hàng."},
			{Version: "1.1.0", Date: "2026-12-06", Note: "Thêm field purchasable — hiện trong cửa hàng nhưng chỉ nhận qua quà tặng/sự kiện (không mua bằng xu)."},
		},
		Handler: handleGetCatalog,
	})

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "BUY_ITEM", HTTPMethod: "POST", RoutePath: "/shop/buy",
		Description: "Mua 1 vật phẩm — kiểm tra đủ xu, còn hàng, chưa sở hữu (món không cộng dồn) rồi trừ xu/tồn kho và thêm vào kho đồ trong 1 giao dịch.",
		AuthLevel:   "APP_SIGN_USER_JWT", RequireUserJWT: true,
		RequestSchema: []workspaces.ParamSpec{
			{Name: "item_code", In: "body", Type: "string", Required: true},
			{Name: "qty", In: "body", Type: "number"},
		},
		SuccessSample: map[string]interface{}{
			"coins": 11300, "item": map[string]interface{}{"item_code": "sayain", "type": "supply", "qty": 4, "level": 0}, "stock": nil,
		},
		BusinessErrors: []workspaces.BusinessError{
			{Code: "MOTO_SHOP_INSUFFICIENT_COINS", HTTPStatus: 402, Message: "Không đủ xu."},
			{Code: "MOTO_SHOP_ALREADY_OWNED", HTTPStatus: 409, Message: "Bạn đã sở hữu vật phẩm này."},
			{Code: "MOTO_SHOP_OUT_OF_STOCK", HTTPStatus: 409, Message: "Vật phẩm đã hết hàng."},
			{Code: "MOTO_SHOP_ITEM_NOT_FOUND", HTTPStatus: 404, Message: "Vật phẩm không tồn tại."},
			{Code: "MOTO_SHOP_NOT_PURCHASABLE", HTTPStatus: 409, Message: "Vật phẩm này không thể mua trực tiếp, chỉ nhận qua quà tặng/sự kiện."},
		},
		Changelog: []workspaces.ChangelogEntry{
			{Version: "1.0.0", Date: "2026-12-05", Note: "Khởi tạo mua vật phẩm."},
			{Version: "1.1.0", Date: "2026-12-06", Note: "Từ chối mua món purchasable=false (vật phẩm chỉ tặng qua sự kiện/admin)."},
		},
		Handler: handleBuyItem,
	})

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "SELL_ITEM", HTTPMethod: "POST", RoutePath: "/shop/sell",
		Description: "Bán lại 1 vật phẩm trong kho đồ để lấy xu theo sell_price. Không bán được món đang dùng hoặc món khởi đầu.",
		AuthLevel:   "APP_SIGN_USER_JWT", RequireUserJWT: true,
		RequestSchema: []workspaces.ParamSpec{
			{Name: "item_code", In: "body", Type: "string", Required: true},
			{Name: "qty", In: "body", Type: "number"},
		},
		SuccessSample: map[string]interface{}{
			"coins": 13100, "item": map[string]interface{}{"item_code": "sayain", "type": "supply", "qty": 2, "level": 0}, "earned": 600,
		},
		BusinessErrors: []workspaces.BusinessError{
			{Code: "MOTO_SHOP_NOT_OWNED", HTTPStatus: 409, Message: "Bạn không có vật phẩm này."},
			{Code: "MOTO_SHOP_ITEM_EQUIPPED", HTTPStatus: 409, Message: "Không thể bán vật phẩm đang dùng."},
			{Code: "MOTO_SHOP_NOT_SELLABLE", HTTPStatus: 409, Message: "Vật phẩm này không thể bán."},
		},
		Changelog: []workspaces.ChangelogEntry{{Version: "1.0.0", Date: "2026-12-05", Note: "Khởi tạo bán vật phẩm."}},
		Handler:   handleSellItem,
	})

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "UPGRADE_ITEM", HTTPMethod: "POST", RoutePath: "/shop/upgrade",
		Description: "Nâng 1 cấp cho 1 mục nâng cấp xe (armor/engine/cc/tires/nitro) theo level_prices của danh mục.",
		AuthLevel:   "APP_SIGN_USER_JWT", RequireUserJWT: true,
		RequestSchema: []workspaces.ParamSpec{
			{Name: "upgrade_code", In: "body", Type: "string", Required: true, Enum: []string{"armor", "engine", "cc", "tires", "nitro"}},
		},
		SuccessSample: map[string]interface{}{
			"coins": 10900, "item": map[string]interface{}{"item_code": "engine", "type": "upgrade", "qty": 1, "level": 3}, "next_price": 5000,
		},
		BusinessErrors: []workspaces.BusinessError{
			{Code: "MOTO_SHOP_INSUFFICIENT_COINS", HTTPStatus: 402, Message: "Không đủ xu."},
			{Code: "MOTO_SHOP_MAX_LEVEL", HTTPStatus: 409, Message: "Đã đạt cấp tối đa."},
		},
		Changelog: []workspaces.ChangelogEntry{{Version: "1.0.0", Date: "2026-12-05", Note: "Khởi tạo nâng cấp."}},
		Handler:   handleUpgradeItem,
	})
}

type itemRow struct {
	itemCode    string
	itemType    string
	price       int64
	levelPrices []int64
	sellPrice   int64
	stackable   bool
	maxLevel    int
	stock       *int
	sellable    bool
	starter     bool
	active      bool
	purchasable bool
}

func loadItem(c *fiber.Ctx, tx pgx.Tx, itemCode string) (*itemRow, *apperrors.AppError) {
	var it itemRow
	var levelPricesRaw []byte
	row := tx.QueryRow(c.Context(), `
		SELECT item_code, type, price, level_prices, sell_price, stackable, max_level, stock, sellable, starter, active, purchasable
		FROM items WHERE item_code = $1`, itemCode)
	if err := row.Scan(&it.itemCode, &it.itemType, &it.price, &levelPricesRaw, &it.sellPrice, &it.stackable,
		&it.maxLevel, &it.stock, &it.sellable, &it.starter, &it.active, &it.purchasable); err != nil {
		if err == pgx.ErrNoRows {
			return nil, errItemNotFound
		}
		return nil, apperrors.ErrInternal
	}
	if len(levelPricesRaw) > 0 {
		_ = json.Unmarshal(levelPricesRaw, &it.levelPrices)
	}
	return &it, nil
}

func handleGetCatalog(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	typeFilter := c.Query("type")
	rows, err := tx.Query(c.Context(), `
		SELECT item_code, type, name, price, level_prices, sell_price, stackable, max_level, stock, active, purchasable
		FROM items WHERE active = true AND ($1 = '' OR type = $1) ORDER BY type, sort_order, item_code`, typeFilter)
	if err != nil {
		return nil, apperrors.ErrInternal
	}
	defer rows.Close()

	items := []map[string]interface{}{}
	for rows.Next() {
		var itemCode, itemType, name string
		var price, sellPrice int64
		var stackable, active, purchasable bool
		var maxLevel int
		var stock *int
		var levelPricesRaw []byte
		if err := rows.Scan(&itemCode, &itemType, &name, &price, &levelPricesRaw, &sellPrice, &stackable, &maxLevel, &stock, &active, &purchasable); err != nil {
			return nil, apperrors.ErrInternal
		}
		entry := map[string]interface{}{
			"item_code": itemCode, "type": itemType, "name": name, "price": price, "sell_price": sellPrice,
			"stackable": stackable, "max_level": maxLevel, "stock": stockToJSON(stock), "active": active,
			"purchasable": purchasable,
		}
		if len(levelPricesRaw) > 0 {
			var lp []int64
			_ = json.Unmarshal(levelPricesRaw, &lp)
			entry["level_prices"] = lp
		}
		items = append(items, entry)
	}
	return map[string]interface{}{"items": items}, nil
}

func stockToJSON(stock *int) interface{} {
	if stock == nil {
		return nil
	}
	return *stock
}

// findIdempotentCoinTx tìm 1 giao dịch xu đã xử lý trước đó theo (user_id, idempotency_key,
// reason) — dùng để trả lại kết quả cũ thay vì xử lý lại (chống gửi trùng khi mạng chập chờn,
// mục 6 Order Format BUY_ITEM/SELL_ITEM/UPGRADE_ITEM).
func findIdempotentCoinTx(c *fiber.Ctx, tx pgx.Tx, userID, idemKey, reason string) (bool, error) {
	if idemKey == "" {
		return false, nil
	}
	var exists bool
	err := tx.QueryRow(c.Context(),
		`SELECT EXISTS(SELECT 1 FROM coin_transactions WHERE user_id = $1 AND idempotency_key = $2 AND reason = $3)`,
		userID, idemKey, reason).Scan(&exists)
	return exists, err
}

func handleBuyItem(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	userID := currentUserID(c)
	itemCode := stringField(body, "item_code")
	qty := intFieldDefault(body, "qty", 1)
	if qty < 1 || qty > 99 {
		return nil, apperrors.New(422, "VAL_INVALID_PARAMETERS", "qty phải trong khoảng 1-99.")
	}
	idemKey := c.Get("Idempotency-Key")

	it, aerr := loadItem(c, tx, itemCode)
	if aerr != nil {
		return nil, aerr
	}
	if !it.active {
		return nil, errItemNotFound
	}
	if !it.purchasable {
		return nil, errItemNotPurchasable
	}
	if !it.stackable {
		qty = 1
		var ownedQty int
		if err := tx.QueryRow(c.Context(), `SELECT COALESCE(qty,0) FROM inventory WHERE user_id = $1 AND item_code = $2`, userID, itemCode).Scan(&ownedQty); err == nil && ownedQty > 0 {
			if hit, ierr := findIdempotentCoinTx(c, tx, userID, idemKey, "buy"); ierr == nil && hit {
				return buyItemResponse(c, tx, userID, itemCode, it)
			}
			return nil, apperrors.New(409, "MOTO_SHOP_ALREADY_OWNED", "Bạn đã sở hữu vật phẩm này.")
		}
	}

	if hit, err := findIdempotentCoinTx(c, tx, userID, idemKey, "buy"); err != nil {
		return nil, apperrors.ErrInternal
	} else if hit {
		return buyItemResponse(c, tx, userID, itemCode, it)
	}

	var remainingStock *int
	if it.stock != nil {
		var newStock int
		row := tx.QueryRow(c.Context(), `UPDATE items SET stock = stock - $1, updated_at = NOW() WHERE item_code = $2 AND stock >= $1 RETURNING stock`, qty, itemCode)
		if err := row.Scan(&newStock); err != nil {
			return nil, apperrors.New(409, "MOTO_SHOP_OUT_OF_STOCK", "Vật phẩm đã hết hàng.")
		}
		remainingStock = &newStock
	}

	totalCost := it.price * int64(qty)
	var coins int64
	if err := tx.QueryRow(c.Context(), `SELECT coins FROM wallets WHERE user_id = $1 FOR UPDATE`, userID).Scan(&coins); err != nil {
		return nil, apperrors.ErrInternal
	}
	if coins < totalCost {
		return nil, errInsufficientCoins
	}
	newCoins := coins - totalCost
	if _, err := tx.Exec(c.Context(), `UPDATE wallets SET coins = $1, updated_at = NOW() WHERE user_id = $2`, newCoins, userID); err != nil {
		return nil, apperrors.ErrInternal
	}

	var newQty, newLevel int
	row := tx.QueryRow(c.Context(), `
		INSERT INTO inventory (user_id, item_code, qty, level) VALUES ($1,$2,$3,0)
		ON CONFLICT (user_id, item_code) DO UPDATE SET qty = inventory.qty + EXCLUDED.qty, updated_at = NOW()
		RETURNING qty, level`, userID, itemCode, qty)
	if err := row.Scan(&newQty, &newLevel); err != nil {
		return nil, apperrors.ErrInternal
	}

	if _, err := tx.Exec(c.Context(), `
		INSERT INTO coin_transactions (user_id, delta, balance_after, reason, item_code, qty, idempotency_key)
		VALUES ($1,$2,$3,'buy',$4,$5,$6)`,
		userID, -totalCost, newCoins, itemCode, qty, nullableString(idemKey)); err != nil {
		if workspaces.IsUniqueViolation(err) {
			return nil, apperrors.New(409, "MOTO_REQUEST_IN_PROGRESS", "Yêu cầu đang được xử lý, vui lòng thử lại.")
		}
		return nil, apperrors.ErrInternal
	}

	return map[string]interface{}{
		"coins": newCoins,
		"item":  map[string]interface{}{"item_code": itemCode, "type": it.itemType, "qty": newQty, "level": newLevel},
		"stock": stockToJSON(remainingStock),
	}, nil
}

func buyItemResponse(c *fiber.Ctx, tx pgx.Tx, userID, itemCode string, it *itemRow) (interface{}, *apperrors.AppError) {
	var coins int64
	if err := tx.QueryRow(c.Context(), `SELECT coins FROM wallets WHERE user_id = $1`, userID).Scan(&coins); err != nil {
		return nil, apperrors.ErrInternal
	}
	var qty, level int
	_ = tx.QueryRow(c.Context(), `SELECT qty, level FROM inventory WHERE user_id = $1 AND item_code = $2`, userID, itemCode).Scan(&qty, &level)
	var stock *int
	_ = tx.QueryRow(c.Context(), `SELECT stock FROM items WHERE item_code = $1`, itemCode).Scan(&stock)
	return map[string]interface{}{
		"coins": coins,
		"item":  map[string]interface{}{"item_code": itemCode, "type": it.itemType, "qty": qty, "level": level},
		"stock": stockToJSON(stock),
	}, nil
}

func handleSellItem(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	userID := currentUserID(c)
	itemCode := stringField(body, "item_code")
	qty := intFieldDefault(body, "qty", 1)
	if qty < 1 || qty > 99 {
		return nil, apperrors.New(422, "VAL_INVALID_PARAMETERS", "qty phải trong khoảng 1-99.")
	}
	idemKey := c.Get("Idempotency-Key")

	if hit, err := findIdempotentCoinTx(c, tx, userID, idemKey, "sell"); err != nil {
		return nil, apperrors.ErrInternal
	} else if hit {
		var coins int64
		if err := tx.QueryRow(c.Context(), `SELECT coins FROM wallets WHERE user_id = $1`, userID).Scan(&coins); err != nil {
			return nil, apperrors.ErrInternal
		}
		var invQty, invLevel int
		var itemType string
		_ = tx.QueryRow(c.Context(), `SELECT COALESCE(qty,0), COALESCE(level,0) FROM inventory WHERE user_id=$1 AND item_code=$2`, userID, itemCode).Scan(&invQty, &invLevel)
		_ = tx.QueryRow(c.Context(), `SELECT type FROM items WHERE item_code=$1`, itemCode).Scan(&itemType)
		var earned int64
		_ = tx.QueryRow(c.Context(), `SELECT COALESCE(-delta,0) FROM coin_transactions WHERE user_id=$1 AND idempotency_key=$2 AND reason='sell'`, userID, idemKey).Scan(&earned)
		return map[string]interface{}{
			"coins": coins, "item": map[string]interface{}{"item_code": itemCode, "type": itemType, "qty": invQty, "level": invLevel}, "earned": earned,
		}, nil
	}

	it, aerr := loadItem(c, tx, itemCode)
	if aerr != nil {
		return nil, aerr
	}
	if it.starter || !it.sellable {
		return nil, apperrors.New(409, "MOTO_SHOP_NOT_SELLABLE", "Vật phẩm này không thể bán.")
	}

	var equipped bool
	if err := tx.QueryRow(c.Context(), `SELECT EXISTS(SELECT 1 FROM equipment WHERE user_id = $1 AND item_code = $2)`, userID, itemCode).Scan(&equipped); err != nil {
		return nil, apperrors.ErrInternal
	}
	if equipped {
		return nil, apperrors.New(409, "MOTO_SHOP_ITEM_EQUIPPED", "Không thể bán vật phẩm đang dùng.")
	}

	var newQty, level int
	row := tx.QueryRow(c.Context(), `
		UPDATE inventory SET qty = qty - $1, updated_at = NOW() WHERE user_id = $2 AND item_code = $3 AND qty >= $1
		RETURNING qty, level`, qty, userID, itemCode)
	if err := row.Scan(&newQty, &level); err != nil {
		return nil, apperrors.New(409, "MOTO_SHOP_NOT_OWNED", "Bạn không có vật phẩm này.")
	}
	if newQty == 0 {
		if _, err := tx.Exec(c.Context(), `DELETE FROM inventory WHERE user_id = $1 AND item_code = $2 AND qty <= 0`, userID, itemCode); err != nil {
			return nil, apperrors.ErrInternal
		}
	}

	earned := it.sellPrice * int64(qty)
	var newCoins int64
	row = tx.QueryRow(c.Context(), `UPDATE wallets SET coins = coins + $1, updated_at = NOW() WHERE user_id = $2 RETURNING coins`, earned, userID)
	if err := row.Scan(&newCoins); err != nil {
		return nil, apperrors.ErrInternal
	}

	if _, err := tx.Exec(c.Context(), `
		INSERT INTO coin_transactions (user_id, delta, balance_after, reason, item_code, qty, idempotency_key)
		VALUES ($1,$2,$3,'sell',$4,$5,$6)`,
		userID, earned, newCoins, itemCode, qty, nullableString(idemKey)); err != nil {
		if workspaces.IsUniqueViolation(err) {
			return nil, apperrors.New(409, "MOTO_REQUEST_IN_PROGRESS", "Yêu cầu đang được xử lý, vui lòng thử lại.")
		}
		return nil, apperrors.ErrInternal
	}

	return map[string]interface{}{
		"coins":  newCoins,
		"item":   map[string]interface{}{"item_code": itemCode, "type": it.itemType, "qty": newQty, "level": level},
		"earned": earned,
	}, nil
}

func handleUpgradeItem(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	userID := currentUserID(c)
	upgradeCode := stringField(body, "upgrade_code")
	idemKey := c.Get("Idempotency-Key")

	if hit, err := findIdempotentCoinTx(c, tx, userID, idemKey, "upgrade"); err != nil {
		return nil, apperrors.ErrInternal
	} else if hit {
		it, aerr := loadItem(c, tx, upgradeCode)
		if aerr != nil {
			return nil, aerr
		}
		var coins int64
		if err := tx.QueryRow(c.Context(), `SELECT coins FROM wallets WHERE user_id = $1`, userID).Scan(&coins); err != nil {
			return nil, apperrors.ErrInternal
		}
		var level int
		_ = tx.QueryRow(c.Context(), `SELECT level FROM inventory WHERE user_id=$1 AND item_code=$2`, userID, upgradeCode).Scan(&level)
		return map[string]interface{}{
			"coins": coins, "item": map[string]interface{}{"item_code": upgradeCode, "type": "upgrade", "qty": 1, "level": level},
			"next_price": nextUpgradePrice(it, level),
		}, nil
	}

	it, aerr := loadItem(c, tx, upgradeCode)
	if aerr != nil {
		return nil, aerr
	}
	if it.itemType != "upgrade" || !it.active {
		return nil, errItemNotFound
	}

	var currentLevel int
	if err := tx.QueryRow(c.Context(), `SELECT COALESCE(level,0) FROM inventory WHERE user_id = $1 AND item_code = $2`, userID, upgradeCode).Scan(&currentLevel); err != nil && err != pgx.ErrNoRows {
		return nil, apperrors.ErrInternal
	}
	if currentLevel >= it.maxLevel {
		return nil, apperrors.New(409, "MOTO_SHOP_MAX_LEVEL", "Đã đạt cấp tối đa.")
	}
	if currentLevel >= len(it.levelPrices) {
		return nil, apperrors.ErrInternal
	}
	price := it.levelPrices[currentLevel]

	var coins int64
	if err := tx.QueryRow(c.Context(), `SELECT coins FROM wallets WHERE user_id = $1 FOR UPDATE`, userID).Scan(&coins); err != nil {
		return nil, apperrors.ErrInternal
	}
	if coins < price {
		return nil, errInsufficientCoins
	}
	newCoins := coins - price
	if _, err := tx.Exec(c.Context(), `UPDATE wallets SET coins = $1, updated_at = NOW() WHERE user_id = $2`, newCoins, userID); err != nil {
		return nil, apperrors.ErrInternal
	}

	newLevel := currentLevel + 1
	if _, err := tx.Exec(c.Context(), `
		INSERT INTO inventory (user_id, item_code, qty, level) VALUES ($1,$2,1,$3)
		ON CONFLICT (user_id, item_code) DO UPDATE SET level = $3, updated_at = NOW()`,
		userID, upgradeCode, newLevel); err != nil {
		return nil, apperrors.ErrInternal
	}

	if _, err := tx.Exec(c.Context(), `
		INSERT INTO coin_transactions (user_id, delta, balance_after, reason, item_code, qty, idempotency_key)
		VALUES ($1,$2,$3,'upgrade',$4,1,$5)`,
		userID, -price, newCoins, upgradeCode, nullableString(idemKey)); err != nil {
		if workspaces.IsUniqueViolation(err) {
			return nil, apperrors.New(409, "MOTO_REQUEST_IN_PROGRESS", "Yêu cầu đang được xử lý, vui lòng thử lại.")
		}
		return nil, apperrors.ErrInternal
	}

	return map[string]interface{}{
		"coins":      newCoins,
		"item":       map[string]interface{}{"item_code": upgradeCode, "type": "upgrade", "qty": 1, "level": newLevel},
		"next_price": nextUpgradePrice(it, newLevel),
	}, nil
}

func nextUpgradePrice(it *itemRow, level int) interface{} {
	if level >= it.maxLevel || level >= len(it.levelPrices) {
		return nil
	}
	return it.levelPrices[level]
}
