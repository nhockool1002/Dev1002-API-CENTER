// Package motobrawl (inventory.go) — Nhóm Kho đồ: GET_INVENTORY, EQUIP_ITEM, USE_ITEM
// (10, 14-15 trong motobrawl_api_orders.md).
package motobrawl

import (
	"github.com/gofiber/fiber/v2"
	"github.com/jackc/pgx/v5"

	apperrors "dev1002-api-center/core-api/internal/errors"
	"dev1002-api-center/core-api/internal/workspaces"
)

func init() {
	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "GET_INVENTORY", HTTPMethod: "GET", RoutePath: "/inventory",
		Description: "Lấy số xu, toàn bộ kho đồ và món đang dùng ở từng ô của người chơi.",
		AuthLevel:   "APP_SIGN_USER_JWT", RequireUserJWT: true,
		SuccessSample: map[string]interface{}{
			"coins":    12500,
			"items":    []interface{}{map[string]interface{}{"item_code": "m_moped", "type": "bike", "qty": 1, "level": 0}},
			"equipped": map[string]interface{}{"bike": "m_moped", "char": "marine", "weapon": "fist", "paint": "red"},
		},
		Changelog: []workspaces.ChangelogEntry{{Version: "1.0.0", Date: "2026-12-05", Note: "Khởi tạo lấy kho đồ."}},
		Handler:   handleGetInventory,
	})

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "EQUIP_ITEM", HTTPMethod: "PUT", RoutePath: "/inventory/equip",
		Description: "Chọn món đang dùng cho 1 ô trang bị (bike/char/weapon/paint/suit/dash).",
		AuthLevel:   "APP_SIGN_USER_JWT", RequireUserJWT: true,
		RequestSchema: []workspaces.ParamSpec{
			{Name: "slot", In: "body", Type: "string", Required: true, Enum: []string{"bike", "char", "weapon", "paint", "suit", "dash"}},
			{Name: "item_code", In: "body", Type: "string", Required: true},
		},
		SuccessSample: map[string]interface{}{"equipped": map[string]interface{}{"bike": "m_moped", "char": "marine", "weapon": "fist", "paint": "red"}},
		BusinessErrors: []workspaces.BusinessError{
			{Code: "MOTO_INV_NOT_OWNED", HTTPStatus: 409, Message: "Bạn chưa sở hữu vật phẩm này."},
			{Code: "MOTO_INV_WRONG_SLOT", HTTPStatus: 400, Message: "Vật phẩm không dùng được cho ô này."},
		},
		Changelog: []workspaces.ChangelogEntry{{Version: "1.0.0", Date: "2026-12-05", Note: "Khởi tạo trang bị vật phẩm."}},
		Handler:   handleEquipItem,
	})

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "GET_ITEM", HTTPMethod: "GET", RoutePath: "/inventory/item",
		Description: "Chi tiết 1 vật phẩm trong kho đồ: số lượng, cấp, có đang dùng không, mua lúc nào, giá bán lại, nguồn gốc.",
		AuthLevel:   "APP_SIGN_USER_JWT", RequireUserJWT: true,
		RequestSchema: []workspaces.ParamSpec{
			{Name: "item_code", In: "query", Type: "string", Required: true},
		},
		SuccessSample: map[string]interface{}{
			"item_code": "m_sr", "type": "bike", "name": "Sport SR1000", "qty": 1, "level": 0, "equipped": true,
			"sell_price": 25000000, "sellable": true, "acquired_at": "2026-12-05T07:00:00Z", "source": "admin",
		},
		BusinessErrors: []workspaces.BusinessError{
			{Code: "MOTO_INV_NOT_OWNED", HTTPStatus: 404, Message: "Bạn không có vật phẩm này."},
		},
		Changelog: []workspaces.ChangelogEntry{{Version: "1.0.0", Date: "2026-12-05", Note: "Khởi tạo xem chi tiết vật phẩm."}},
		Handler:   handleGetItem,
	})

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "DISCARD_ITEM", HTTPMethod: "POST", RoutePath: "/inventory/discard",
		Description: "Bỏ hẳn 1 vật phẩm khỏi kho đồ mà không nhận xu — dùng cho món không bán được (quà sự kiện, vật phẩm tặng).",
		AuthLevel:   "APP_SIGN_USER_JWT", RequireUserJWT: true,
		RequestSchema: []workspaces.ParamSpec{
			{Name: "item_code", In: "body", Type: "string", Required: true},
			{Name: "qty", In: "body", Type: "number"},
		},
		SuccessSample: map[string]interface{}{"item": map[string]interface{}{"item_code": "snack", "type": "supply", "qty": 0, "level": 0}},
		BusinessErrors: []workspaces.BusinessError{
			{Code: "MOTO_INV_NOT_OWNED", HTTPStatus: 409, Message: "Bạn không có vật phẩm này."},
			{Code: "MOTO_INV_CANNOT_DISCARD", HTTPStatus: 409, Message: "Không thể bỏ vật phẩm này."},
		},
		Changelog: []workspaces.ChangelogEntry{{Version: "1.0.0", Date: "2026-12-05", Note: "Khởi tạo bỏ vật phẩm."}},
		Handler:   handleDiscardItem,
	})

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "USE_ITEM", HTTPMethod: "POST", RoutePath: "/inventory/use",
		Description: "Trừ vật phẩm tiêu hao (type=supply) khi người chơi dùng trong cuộc đua. Nếu 1 dòng vượt số đang có thì từ chối cả yêu cầu.",
		AuthLevel:   "APP_SIGN_USER_JWT", RequireUserJWT: true,
		RequestSchema: []workspaces.ParamSpec{
			{Name: "uses", In: "body", Type: "array", Required: true, Description: `Mảng 1-20 phần tử {item_code, qty}, VD: {"uses":[{"item_code":"sayain","qty":2}]}`},
		},
		SuccessSample: map[string]interface{}{"items": []interface{}{map[string]interface{}{"item_code": "sayain", "type": "supply", "qty": 1, "level": 0}}},
		BusinessErrors: []workspaces.BusinessError{
			{Code: "MOTO_INV_INSUFFICIENT_QTY", HTTPStatus: 409, Message: "Đã hết vật phẩm."},
			{Code: "MOTO_INV_NOT_CONSUMABLE", HTTPStatus: 400, Message: "Vật phẩm này không dùng theo lượt."},
		},
		Changelog: []workspaces.ChangelogEntry{{Version: "1.0.0", Date: "2026-12-05", Note: "Khởi tạo dùng vật phẩm tiêu hao."}},
		Handler:   handleUseItem,
	})
}

func loadEquipped(c *fiber.Ctx, tx pgx.Tx, userID string) (map[string]interface{}, *apperrors.AppError) {
	rows, err := tx.Query(c.Context(), `SELECT slot, item_code FROM equipment WHERE user_id = $1`, userID)
	if err != nil {
		return nil, apperrors.ErrInternal
	}
	defer rows.Close()
	equipped := map[string]interface{}{}
	for rows.Next() {
		var slot, itemCode string
		if err := rows.Scan(&slot, &itemCode); err != nil {
			return nil, apperrors.ErrInternal
		}
		equipped[slot] = itemCode
	}
	return equipped, nil
}

func handleGetInventory(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	userID := currentUserID(c)

	var coins int64
	if err := tx.QueryRow(c.Context(), `SELECT coins FROM wallets WHERE user_id = $1`, userID).Scan(&coins); err != nil {
		return nil, apperrors.ErrInternal
	}

	rows, err := tx.Query(c.Context(), `
		SELECT i.item_code, it.type, i.qty, i.level, i.source FROM inventory i
		JOIN items it ON it.item_code = i.item_code
		WHERE i.user_id = $1 ORDER BY it.type, i.item_code`, userID)
	if err != nil {
		return nil, apperrors.ErrInternal
	}
	items := []map[string]interface{}{}
	for rows.Next() {
		var itemCode, itemType, source string
		var qty, level int
		if err := rows.Scan(&itemCode, &itemType, &qty, &level, &source); err != nil {
			rows.Close()
			return nil, apperrors.ErrInternal
		}
		items = append(items, map[string]interface{}{"item_code": itemCode, "type": itemType, "qty": qty, "level": level, "source": source})
	}
	rows.Close()

	equipped, aerr := loadEquipped(c, tx, userID)
	if aerr != nil {
		return nil, aerr
	}
	return map[string]interface{}{"coins": coins, "items": items, "equipped": equipped}, nil
}

func handleGetItem(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	userID := currentUserID(c)
	itemCode := c.Query("item_code")

	var itemType, name, source string
	var qty, level int
	var sellPrice int64
	var sellable bool
	var acquiredAt interface{}
	row := tx.QueryRow(c.Context(), `
		SELECT it.type, it.name, i.qty, i.level, it.sell_price, it.sellable, i.acquired_at, i.source
		FROM inventory i JOIN items it ON it.item_code = i.item_code
		WHERE i.user_id = $1 AND i.item_code = $2`, userID, itemCode)
	if err := row.Scan(&itemType, &name, &qty, &level, &sellPrice, &sellable, &acquiredAt, &source); err != nil {
		if err == pgx.ErrNoRows {
			return nil, apperrors.New(404, "MOTO_INV_NOT_OWNED", "Bạn không có vật phẩm này.")
		}
		return nil, apperrors.ErrInternal
	}

	var equipped bool
	if err := tx.QueryRow(c.Context(), `SELECT EXISTS(SELECT 1 FROM equipment WHERE user_id = $1 AND item_code = $2)`, userID, itemCode).Scan(&equipped); err != nil {
		return nil, apperrors.ErrInternal
	}

	return map[string]interface{}{
		"item_code": itemCode, "type": itemType, "name": name, "qty": qty, "level": level, "equipped": equipped,
		"sell_price": sellPrice, "sellable": sellable, "acquired_at": acquiredAt, "source": source,
	}, nil
}

func handleDiscardItem(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	userID := currentUserID(c)
	itemCode := stringField(body, "item_code")
	qty := intFieldDefault(body, "qty", 1)
	if qty < 1 || qty > 99 {
		return nil, apperrors.New(422, "VAL_INVALID_PARAMETERS", "qty phải trong khoảng 1-99.")
	}

	var itemType string
	var starter bool
	row := tx.QueryRow(c.Context(), `SELECT type, starter FROM items WHERE item_code = $1`, itemCode)
	if err := row.Scan(&itemType, &starter); err != nil {
		if err == pgx.ErrNoRows {
			return nil, errItemNotFound
		}
		return nil, apperrors.ErrInternal
	}
	if starter {
		return nil, apperrors.New(409, "MOTO_INV_CANNOT_DISCARD", "Không thể bỏ vật phẩm này.")
	}

	var equipped bool
	if err := tx.QueryRow(c.Context(), `SELECT EXISTS(SELECT 1 FROM equipment WHERE user_id = $1 AND item_code = $2)`, userID, itemCode).Scan(&equipped); err != nil {
		return nil, apperrors.ErrInternal
	}
	if equipped {
		return nil, apperrors.New(409, "MOTO_INV_CANNOT_DISCARD", "Không thể bỏ vật phẩm này.")
	}

	var newQty, level int
	updRow := tx.QueryRow(c.Context(), `
		UPDATE inventory SET qty = qty - $1, updated_at = NOW() WHERE user_id = $2 AND item_code = $3 AND qty >= $1
		RETURNING qty, level`, qty, userID, itemCode)
	if err := updRow.Scan(&newQty, &level); err != nil {
		return nil, apperrors.New(409, "MOTO_INV_NOT_OWNED", "Bạn không có vật phẩm này.")
	}
	if newQty == 0 {
		if _, err := tx.Exec(c.Context(), `DELETE FROM inventory WHERE user_id = $1 AND item_code = $2 AND qty <= 0`, userID, itemCode); err != nil {
			return nil, apperrors.ErrInternal
		}
	}

	return map[string]interface{}{"item": map[string]interface{}{"item_code": itemCode, "type": itemType, "qty": newQty, "level": level}}, nil
}

func handleEquipItem(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	userID := currentUserID(c)
	slot := stringField(body, "slot")
	itemCode := stringField(body, "item_code")

	var itemType string
	var owned int
	row := tx.QueryRow(c.Context(), `
		SELECT it.type, COALESCE(inv.qty, 0) FROM items it
		LEFT JOIN inventory inv ON inv.item_code = it.item_code AND inv.user_id = $1
		WHERE it.item_code = $2`, userID, itemCode)
	if err := row.Scan(&itemType, &owned); err != nil {
		if err == pgx.ErrNoRows {
			return nil, apperrors.New(409, "MOTO_INV_NOT_OWNED", "Bạn chưa sở hữu vật phẩm này.")
		}
		return nil, apperrors.ErrInternal
	}
	if owned <= 0 {
		return nil, apperrors.New(409, "MOTO_INV_NOT_OWNED", "Bạn chưa sở hữu vật phẩm này.")
	}
	if itemType != slot {
		return nil, apperrors.New(400, "MOTO_INV_WRONG_SLOT", "Vật phẩm không dùng được cho ô này.")
	}

	if _, err := tx.Exec(c.Context(), `
		INSERT INTO equipment (user_id, slot, item_code) VALUES ($1,$2,$3)
		ON CONFLICT (user_id, slot) DO UPDATE SET item_code = EXCLUDED.item_code, updated_at = NOW()`,
		userID, slot, itemCode); err != nil {
		return nil, apperrors.ErrInternal
	}

	equipped, aerr := loadEquipped(c, tx, userID)
	if aerr != nil {
		return nil, aerr
	}
	return map[string]interface{}{"equipped": equipped}, nil
}

type useRequest struct {
	ItemCode string  `json:"item_code"`
	Qty      float64 `json:"qty"`
}

func handleUseItem(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	userID := currentUserID(c)
	rawUses, _ := body["uses"].([]interface{})
	if len(rawUses) == 0 || len(rawUses) > 20 {
		return nil, apperrors.New(422, "VAL_INVALID_PARAMETERS", "uses phải có 1-20 phần tử.")
	}

	// Gộp theo item_code (giữ thứ tự xuất hiện lần đầu) để xử lý đúng khi 1 item_code lặp lại.
	order := []string{}
	totals := map[string]int{}
	for _, raw := range rawUses {
		m, ok := raw.(map[string]interface{})
		if !ok {
			return nil, apperrors.New(422, "VAL_INVALID_PARAMETERS", "Mỗi phần tử của uses phải là object {item_code, qty}.")
		}
		itemCode, _ := m["item_code"].(string)
		qtyF, _ := m["qty"].(float64)
		qty := int(qtyF)
		if itemCode == "" || qty < 1 || qty > 99 {
			return nil, apperrors.New(422, "VAL_INVALID_PARAMETERS", "item_code bắt buộc và qty phải 1-99.")
		}
		if _, seen := totals[itemCode]; !seen {
			order = append(order, itemCode)
		}
		totals[itemCode] += qty
	}

	// Bước 1: xác thực TOÀN BỘ trước khi ghi bất kỳ dòng nào (vượt 1 dòng -> từ chối cả yêu cầu).
	type checked struct {
		itemType     string
		currentQty   int
		currentLevel int
	}
	state := map[string]checked{}
	for _, itemCode := range order {
		need := totals[itemCode]
		var itemType string
		var qty, level int
		row := tx.QueryRow(c.Context(), `
			SELECT it.type, COALESCE(inv.qty,0), COALESCE(inv.level,0) FROM items it
			LEFT JOIN inventory inv ON inv.item_code = it.item_code AND inv.user_id = $1
			WHERE it.item_code = $2`, userID, itemCode)
		if err := row.Scan(&itemType, &qty, &level); err != nil {
			if err == pgx.ErrNoRows {
				return nil, errItemNotFound
			}
			return nil, apperrors.ErrInternal
		}
		if itemType != "supply" {
			return nil, apperrors.New(400, "MOTO_INV_NOT_CONSUMABLE", "Vật phẩm này không dùng theo lượt.")
		}
		if qty < need {
			return nil, apperrors.New(409, "MOTO_INV_INSUFFICIENT_QTY", "Đã hết vật phẩm.")
		}
		state[itemCode] = checked{itemType: itemType, currentQty: qty, currentLevel: level}
	}

	// Bước 2: đã xác thực xong toàn bộ, giờ mới ghi.
	items := make([]map[string]interface{}, 0, len(order))
	for _, itemCode := range order {
		need := totals[itemCode]
		st := state[itemCode]
		newQty := st.currentQty - need
		if _, err := tx.Exec(c.Context(), `UPDATE inventory SET qty = $1, updated_at = NOW() WHERE user_id = $2 AND item_code = $3`, newQty, userID, itemCode); err != nil {
			return nil, apperrors.ErrInternal
		}
		items = append(items, map[string]interface{}{"item_code": itemCode, "type": st.itemType, "qty": newQty, "level": st.currentLevel})
	}

	return map[string]interface{}{"items": items}, nil
}
