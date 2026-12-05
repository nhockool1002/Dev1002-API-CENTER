// Package motobrawl (eventsengine.go) — hiệu ứng sự kiện áp dụng TỰ ĐỘNG trong SUBMIT_RESULT
// (races.go): nhân xu (coin_multiplier) và cộng điểm sự kiện tích điểm (type=points). Chỉ lấy
// SỰ KIỆN ĐANG CHẠY ĐẦU TIÊN của mỗi loại — game không gửi nhiều sự kiện cùng loại cùng lúc theo
// thiết kế phụ lục (mục 6 Order Format #42: "effects ... do máy chủ áp dụng ... trong
// SUBMIT_RESULT và BUY_ITEM"). Giảm giá cửa hàng (shop_discount_pct trong BUY_ITEM/GET_CATALOG)
// CHƯA nối — phạm vi đợt này ưu tiên 34 API + CMS theo đúng yêu cầu, phần giảm giá cửa hàng chỉ
// là hiệu ứng hiển thị phụ, có thể làm tiếp sau khi game có giao diện sự kiện.
package motobrawl

import (
	"encoding/json"

	"github.com/gofiber/fiber/v2"
	"github.com/jackc/pgx/v5"

	apperrors "dev1002-api-center/core-api/internal/errors"
)

type eventEffects struct {
	CoinMultiplier  int    `json:"coin_multiplier"`
	ShopDiscountPct int    `json:"shop_discount_pct"`
	FeaturedMap     string `json:"featured_map"`
}

// activeEventIDByType trả event_id ĐANG CHẠY ĐẦU TIÊN (theo starts_at) của 1 type, kèm effects
// đã parse (chỉ cho multiplier/discount) — rỗng nếu không có sự kiện nào đang chạy.
func activeEventIDByType(c *fiber.Ctx, tx pgx.Tx, eventType string) (eventID string, effects eventEffects, aerr *apperrors.AppError) {
	var effectsRaw []byte
	err := tx.QueryRow(c.Context(), `
		SELECT event_id, effects FROM events
		WHERE active = true AND type = $1 AND starts_at <= NOW() AND ends_at >= NOW()
		ORDER BY starts_at ASC LIMIT 1`, eventType).Scan(&eventID, &effectsRaw)
	if err != nil {
		if err == pgx.ErrNoRows {
			return "", eventEffects{}, nil
		}
		return "", eventEffects{}, apperrors.ErrInternal
	}
	_ = json.Unmarshal(effectsRaw, &effects)
	return eventID, effects, nil
}

// applyRacePoints cộng điểm vào user_events của sự kiện type=points ĐANG CHẠY (nếu có), theo
// công thức mặc định: về đích +10, top 3 +10 nữa, mỗi lần hạ gục +1 (mục 6 Order Format #43).
// Trả về (event_id, điểm vừa cộng) — "" nếu không có sự kiện points nào đang chạy.
func applyRacePoints(c *fiber.Ctx, tx pgx.Tx, userID string, rank, kos int) (string, int, *apperrors.AppError) {
	eventID, _, aerr := activeEventIDByType(c, tx, "points")
	if aerr != nil {
		return "", 0, aerr
	}
	if eventID == "" {
		return "", 0, nil
	}

	points := 10 + kos
	if rank <= 3 {
		points += 10
	}
	if _, err := tx.Exec(c.Context(), `
		INSERT INTO user_events (event_id, user_id, points) VALUES ($1,$2,$3)
		ON CONFLICT (event_id, user_id) DO UPDATE SET points = user_events.points + $3`,
		eventID, userID, points); err != nil {
		return "", 0, apperrors.ErrInternal
	}
	return eventID, points, nil
}

// activeCoinMultiplier trả hệ số nhân xu của sự kiện type=multiplier đang chạy (1 nếu không có).
func activeCoinMultiplier(c *fiber.Ctx, tx pgx.Tx) (int, *apperrors.AppError) {
	_, effects, aerr := activeEventIDByType(c, tx, "multiplier")
	if aerr != nil {
		return 1, aerr
	}
	if effects.CoinMultiplier < 1 {
		return 1, nil
	}
	return effects.CoinMultiplier, nil
}
