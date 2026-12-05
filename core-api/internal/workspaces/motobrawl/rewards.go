// Package motobrawl (rewards.go) — hàm dùng chung để cộng thưởng (xu + vật phẩm) cho CLAIM_MAIL,
// CLAIM_TASK, DAILY_CHECKIN, CLAIM_TOURNAMENT_REWARD, CLAIM_EVENT_REWARD. Mỗi API tự khoá trạng
// thái "đã nhận" của ĐÚNG dòng của nó (claimed_at IS NULL ...) bằng 1 UPDATE nguyên tử TRƯỚC khi
// gọi hàm này, nên hàm này không tự chống gọi trùng — tránh nhận thưởng 2 lần đã được đảm bảo ở
// tầng gọi, không cần thêm Idempotency-Key ở đây (mục 5 phụ lục: "nhận thưởng ... đều khoá ví,
// cộng xu và vật phẩm, đánh dấu đã nhận ... trong cùng một transaction; nhận hai lần phải trả
// 409" — khoá bằng chính cột claimed_at của bảng tương ứng).
package motobrawl

import (
	"github.com/gofiber/fiber/v2"
	"github.com/jackc/pgx/v5"

	apperrors "dev1002-api-center/core-api/internal/errors"
)

type rewardItemSpec struct {
	ItemCode string
	Qty      int
}

func parseRewardItems(raw interface{}) []rewardItemSpec {
	arr, _ := raw.([]interface{})
	items := make([]rewardItemSpec, 0, len(arr))
	for _, v := range arr {
		m, ok := v.(map[string]interface{})
		if !ok {
			continue
		}
		code, _ := m["item_code"].(string)
		qtyF, _ := m["qty"].(float64)
		if code == "" {
			continue
		}
		qty := int(qtyF)
		if qty < 1 {
			qty = 1
		}
		items = append(items, rewardItemSpec{ItemCode: code, Qty: qty})
	}
	return items
}

// grantReward cộng coins + items cho userID trong giao dịch tx đang mở, ghi 1 dòng
// coin_transactions (reason) nếu có xu thay đổi. Vật phẩm KHÔNG cộng dồn (stackable=false) mà
// người chơi đã sở hữu thì đổi thành xu theo sell_price thay vì cộng thêm (mục 5 "Quy tắc xử lý
// cần giữ"). source là giá trị ghi vào inventory.source (task/checkin/tournament/event/mail).
func grantReward(c *fiber.Ctx, tx pgx.Tx, userID, reason, source string, coins int64, items []rewardItemSpec) (newCoins, grantedCoins int64, resultItems []map[string]interface{}, aerr *apperrors.AppError) {
	grantedCoins = coins
	resultItems = []map[string]interface{}{}

	for _, it := range items {
		var itemType string
		var stackable bool
		var sellPrice int64
		row := tx.QueryRow(c.Context(), `SELECT type, stackable, sell_price FROM items WHERE item_code = $1`, it.ItemCode)
		if err := row.Scan(&itemType, &stackable, &sellPrice); err != nil {
			if err == pgx.ErrNoRows {
				return 0, 0, nil, errItemNotFound
			}
			return 0, 0, nil, apperrors.ErrInternal
		}

		if !stackable {
			var owned int
			err := tx.QueryRow(c.Context(), `SELECT COALESCE(qty,0) FROM inventory WHERE user_id = $1 AND item_code = $2`, userID, it.ItemCode).Scan(&owned)
			if err != nil && err != pgx.ErrNoRows {
				return 0, 0, nil, apperrors.ErrInternal
			}
			if owned > 0 {
				grantedCoins += sellPrice * int64(it.Qty)
				continue
			}
		}

		var newQty, newLevel int
		invRow := tx.QueryRow(c.Context(), `
			INSERT INTO inventory (user_id, item_code, qty, level, source) VALUES ($1,$2,$3,0,$4)
			ON CONFLICT (user_id, item_code) DO UPDATE SET qty = inventory.qty + EXCLUDED.qty, updated_at = NOW()
			RETURNING qty, level`, userID, it.ItemCode, it.Qty, source)
		if err := invRow.Scan(&newQty, &newLevel); err != nil {
			return 0, 0, nil, apperrors.ErrInternal
		}
		resultItems = append(resultItems, map[string]interface{}{"item_code": it.ItemCode, "type": itemType, "qty": newQty, "level": newLevel})
	}

	if grantedCoins != 0 {
		if err := tx.QueryRow(c.Context(), `UPDATE wallets SET coins = coins + $1, updated_at = NOW() WHERE user_id = $2 RETURNING coins`, grantedCoins, userID).Scan(&newCoins); err != nil {
			return 0, 0, nil, apperrors.ErrInternal
		}
		if _, err := tx.Exec(c.Context(), `INSERT INTO coin_transactions (user_id, delta, balance_after, reason) VALUES ($1,$2,$3,$4)`,
			userID, grantedCoins, newCoins, reason); err != nil {
			return 0, 0, nil, apperrors.ErrInternal
		}
	} else {
		if err := tx.QueryRow(c.Context(), `SELECT coins FROM wallets WHERE user_id = $1`, userID).Scan(&newCoins); err != nil {
			return 0, 0, nil, apperrors.ErrInternal
		}
	}

	return newCoins, grantedCoins, resultItems, nil
}
