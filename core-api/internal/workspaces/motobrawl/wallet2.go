// Package motobrawl (wallet2.go) — Nhóm Ví đợt 2: GET_WALLET_HISTORY, SPEND_COINS, CLAIM_BONUS
// (24-26 trong motobrawl_api_orders_batch2.md).
//
// SPEND_COINS/CLAIM_BONUS dùng chung bảng bonus_limits (mức trần mỗi lần/mỗi ngày theo từng
// "reason" con — fuel/rest/repair/entry_fee cho spend, photo/tour_stage/pickup/consolation cho
// earn — xem seed-data) + bonus_usage (đã dùng bao nhiêu trong ngày). Ghi vào coin_transactions
// với reason chung ('spend'/'bonus') và lưu reason con vào cột "ref" (mới thêm ở routes.go) —
// khớp đúng mẫu reason của GET_WALLET_HISTORY (buy, sell, upgrade, race_reward, spend, bonus,
// task, checkin, tournament, event, mail, admin).
package motobrawl

import (
	"strconv"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/jackc/pgx/v5"

	apperrors "dev1002-api-center/core-api/internal/errors"
	"dev1002-api-center/core-api/internal/workspaces"
)

func init() {
	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "GET_WALLET_HISTORY", HTTPMethod: "GET", RoutePath: "/wallet/transactions",
		Description: "Lịch sử cộng/trừ xu của người chơi, mới nhất trước, phân trang bằng cursor.",
		AuthLevel:   "APP_SIGN_USER_JWT", RequireUserJWT: true,
		RequestSchema: []workspaces.ParamSpec{
			{Name: "limit", In: "query", Type: "number"},
			{Name: "cursor", In: "query", Type: "string"},
		},
		SuccessSample: map[string]interface{}{
			"coins": 12500, "next_cursor": nil,
			"transactions": []interface{}{map[string]interface{}{"id": 1024, "delta": -1200, "balance_after": 12500, "reason": "buy", "item_code": "sayain", "qty": 1, "created_at": "2026-12-05T08:00:00Z"}},
		},
		Changelog: []workspaces.ChangelogEntry{{Version: "1.0.0", Date: "2026-12-05", Note: "Khởi tạo lịch sử ví."}},
		Handler:   handleGetWalletHistory,
	})

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "SPEND_COINS", HTTPMethod: "POST", RoutePath: "/wallet/spend",
		Description: "Trừ xu cho các khoản chi trong lúc chơi không phải mua vật phẩm (đổ xăng, thuê phòng nghỉ, sửa xe, phí vào giải...).",
		AuthLevel:   "APP_SIGN_USER_JWT", RequireUserJWT: true,
		RequestSchema: []workspaces.ParamSpec{
			{Name: "reason", In: "body", Type: "string", Required: true, Enum: []string{"fuel", "rest", "repair", "entry_fee"}},
			{Name: "amount", In: "body", Type: "number", Required: true},
			{Name: "ref", In: "body", Type: "string", MaxLength: 40},
		},
		SuccessSample: map[string]interface{}{"coins": 12440, "spent": 60},
		BusinessErrors: []workspaces.BusinessError{
			{Code: "MOTO_SHOP_INSUFFICIENT_COINS", HTTPStatus: 402, Message: "Không đủ xu."},
			{Code: "MOTO_WALLET_LIMIT_EXCEEDED", HTTPStatus: 422, Message: "Số xu không hợp lệ."},
		},
		Changelog: []workspaces.ChangelogEntry{{Version: "1.0.0", Date: "2026-12-05", Note: "Khởi tạo trừ xu chi phí."}},
		Handler:   handleSpendCoins,
	})

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "CLAIM_BONUS", HTTPMethod: "POST", RoutePath: "/wallet/bonus",
		Description: "Cộng các khoản thưởng nhỏ phát sinh trong lúc chơi (thưởng ảnh, thưởng chặng Phượt, xu nhặt, xu an ủi), có mức trần mỗi lần/mỗi ngày.",
		AuthLevel:   "APP_SIGN_USER_JWT", RequireUserJWT: true,
		RequestSchema: []workspaces.ParamSpec{
			{Name: "reason", In: "body", Type: "string", Required: true, Enum: []string{"photo", "tour_stage", "pickup", "consolation"}},
			{Name: "amount", In: "body", Type: "number", Required: true},
			{Name: "map_id", In: "body", Type: "string"},
		},
		SuccessSample: map[string]interface{}{"coins": 12600, "granted": 100, "daily_left": 900},
		BusinessErrors: []workspaces.BusinessError{
			{Code: "MOTO_WALLET_BONUS_EXHAUSTED", HTTPStatus: 429, Message: "Bạn đã nhận hết thưởng loại này hôm nay."},
		},
		Changelog: []workspaces.ChangelogEntry{{Version: "1.0.0", Date: "2026-12-05", Note: "Khởi tạo thưởng nhỏ trong lúc chơi."}},
		Handler:   handleClaimBonus,
	})
}

type bonusLimit struct {
	kind     string
	maxEach  int64
	maxDaily *int64
}

func loadBonusLimit(c *fiber.Ctx, tx pgx.Tx, reason, kind string) (*bonusLimit, *apperrors.AppError) {
	var bl bonusLimit
	row := tx.QueryRow(c.Context(), `SELECT kind, max_each, max_daily FROM bonus_limits WHERE reason = $1`, reason)
	if err := row.Scan(&bl.kind, &bl.maxEach, &bl.maxDaily); err != nil {
		if err == pgx.ErrNoRows {
			return nil, apperrors.New(422, "VAL_INVALID_PARAMETERS", "reason không hợp lệ.")
		}
		return nil, apperrors.ErrInternal
	}
	if bl.kind != kind {
		return nil, apperrors.New(422, "VAL_INVALID_PARAMETERS", "reason không hợp lệ.")
	}
	return &bl, nil
}

// todayVN trả ngày hiện tại theo giờ Việt Nam (UTC+7) dạng date — dùng chung cho bonus_usage,
// nhiệm vụ ngày và điểm danh (mục 5 phụ lục đợt 2: "Làm mới nhiệm vụ: ... theo ngày Việt Nam").
func todayVN() time.Time {
	return time.Now().UTC().Add(7 * time.Hour).Truncate(24 * time.Hour)
}

func handleGetWalletHistory(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	userID := currentUserID(c)
	limit := c.QueryInt("limit", 30)
	if limit < 1 || limit > 100 {
		limit = 30
	}
	var cursor *int64
	if raw := c.Query("cursor"); raw != "" {
		if v, err := strconv.ParseInt(raw, 10, 64); err == nil {
			cursor = &v
		}
	}

	var coins int64
	if err := tx.QueryRow(c.Context(), `SELECT coins FROM wallets WHERE user_id = $1`, userID).Scan(&coins); err != nil {
		return nil, apperrors.ErrInternal
	}

	rows, err := tx.Query(c.Context(), `
		SELECT id, delta, balance_after, reason, item_code, qty, ref, created_at FROM coin_transactions
		WHERE user_id = $1 AND ($2::bigint IS NULL OR id < $2) ORDER BY id DESC LIMIT $3`, userID, cursor, limit)
	if err != nil {
		return nil, apperrors.ErrInternal
	}
	defer rows.Close()

	txns := []map[string]interface{}{}
	var lastID int64
	for rows.Next() {
		var id int64
		var delta, balanceAfter int64
		var reason string
		var itemCode, ref *string
		var qty *int
		var createdAt interface{}
		if err := rows.Scan(&id, &delta, &balanceAfter, &reason, &itemCode, &qty, &ref, &createdAt); err != nil {
			return nil, apperrors.ErrInternal
		}
		lastID = id
		entry := map[string]interface{}{
			"id": id, "delta": delta, "balance_after": balanceAfter, "reason": reason, "created_at": createdAt,
		}
		if itemCode != nil {
			entry["item_code"] = *itemCode
		}
		if qty != nil {
			entry["qty"] = *qty
		}
		if ref != nil {
			entry["ref"] = *ref
		}
		txns = append(txns, entry)
	}

	var nextCursor interface{}
	if len(txns) == limit {
		nextCursor = strconv.FormatInt(lastID, 10)
	}
	return map[string]interface{}{"coins": coins, "transactions": txns, "next_cursor": nextCursor}, nil
}

func handleSpendCoins(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	userID := currentUserID(c)
	reason := stringField(body, "reason")
	amountF, _ := numberField(body, "amount")
	amount := int64(amountF)
	ref := stringField(body, "ref")
	idemKey := c.Get("Idempotency-Key")
	if amount < 1 || amount > 100000 {
		return nil, apperrors.New(422, "VAL_INVALID_PARAMETERS", "amount phải trong khoảng 1-100000.")
	}

	if hit, err := findIdempotentCoinTx(c, tx, userID, idemKey, "spend"); err != nil {
		return nil, apperrors.ErrInternal
	} else if hit {
		var coins, spent int64
		_ = tx.QueryRow(c.Context(), `SELECT coins FROM wallets WHERE user_id = $1`, userID).Scan(&coins)
		_ = tx.QueryRow(c.Context(), `SELECT COALESCE(-delta,0) FROM coin_transactions WHERE user_id=$1 AND idempotency_key=$2 AND reason='spend'`, userID, idemKey).Scan(&spent)
		return map[string]interface{}{"coins": coins, "spent": spent}, nil
	}

	bl, aerr := loadBonusLimit(c, tx, reason, "spend")
	if aerr != nil {
		return nil, aerr
	}
	if amount > bl.maxEach {
		return nil, apperrors.New(422, "MOTO_WALLET_LIMIT_EXCEEDED", "Số xu không hợp lệ.")
	}

	day := todayVN()
	if bl.maxDaily != nil {
		var usedToday int64
		if err := tx.QueryRow(c.Context(), `SELECT COALESCE(amount,0) FROM bonus_usage WHERE user_id=$1 AND reason=$2 AND day=$3`, userID, reason, day).Scan(&usedToday); err != nil && err != pgx.ErrNoRows {
			return nil, apperrors.ErrInternal
		}
		if usedToday+amount > *bl.maxDaily {
			return nil, apperrors.New(422, "MOTO_WALLET_LIMIT_EXCEEDED", "Số xu không hợp lệ.")
		}
	}

	var coins int64
	if err := tx.QueryRow(c.Context(), `SELECT coins FROM wallets WHERE user_id = $1 FOR UPDATE`, userID).Scan(&coins); err != nil {
		return nil, apperrors.ErrInternal
	}
	if coins < amount {
		return nil, errInsufficientCoins
	}
	newCoins := coins - amount
	if _, err := tx.Exec(c.Context(), `UPDATE wallets SET coins = $1, updated_at = NOW() WHERE user_id = $2`, newCoins, userID); err != nil {
		return nil, apperrors.ErrInternal
	}
	if _, err := tx.Exec(c.Context(), `
		INSERT INTO coin_transactions (user_id, delta, balance_after, reason, ref, idempotency_key)
		VALUES ($1,$2,$3,'spend',$4,$5)`, userID, -amount, newCoins, reason, nullableString(idemKey)); err != nil {
		if workspaces.IsUniqueViolation(err) {
			return nil, apperrors.New(409, "MOTO_REQUEST_IN_PROGRESS", "Yêu cầu đang được xử lý, vui lòng thử lại.")
		}
		return nil, apperrors.ErrInternal
	}
	if _, err := tx.Exec(c.Context(), `
		INSERT INTO bonus_usage (user_id, reason, day, amount) VALUES ($1,$2,$3,$4)
		ON CONFLICT (user_id, reason, day) DO UPDATE SET amount = bonus_usage.amount + EXCLUDED.amount`,
		userID, reason, day, amount); err != nil {
		return nil, apperrors.ErrInternal
	}
	_ = ref // ref của request chỉ dùng để chọn bonus_limits; mã tham chiếu cụ thể (map/giải) không có cột riêng, bỏ qua.

	return map[string]interface{}{"coins": newCoins, "spent": amount}, nil
}

func handleClaimBonus(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	userID := currentUserID(c)
	reason := stringField(body, "reason")
	amountF, _ := numberField(body, "amount")
	amount := int64(amountF)
	idemKey := c.Get("Idempotency-Key")
	if amount < 1 || amount > 5000 {
		return nil, apperrors.New(422, "VAL_INVALID_PARAMETERS", "amount phải trong khoảng 1-5000.")
	}

	if hit, err := findIdempotentCoinTx(c, tx, userID, idemKey, "bonus"); err != nil {
		return nil, apperrors.ErrInternal
	} else if hit {
		var coins, granted int64
		_ = tx.QueryRow(c.Context(), `SELECT coins FROM wallets WHERE user_id = $1`, userID).Scan(&coins)
		_ = tx.QueryRow(c.Context(), `SELECT COALESCE(delta,0) FROM coin_transactions WHERE user_id=$1 AND idempotency_key=$2 AND reason='bonus'`, userID, idemKey).Scan(&granted)
		return map[string]interface{}{"coins": coins, "granted": granted, "daily_left": 0}, nil
	}

	bl, aerr := loadBonusLimit(c, tx, reason, "earn")
	if aerr != nil {
		return nil, aerr
	}

	day := todayVN()
	var usedToday int64
	if err := tx.QueryRow(c.Context(), `SELECT COALESCE(amount,0) FROM bonus_usage WHERE user_id=$1 AND reason=$2 AND day=$3`, userID, reason, day).Scan(&usedToday); err != nil && err != pgx.ErrNoRows {
		return nil, apperrors.ErrInternal
	}

	granted := amount
	if granted > bl.maxEach {
		granted = bl.maxEach
	}
	dailyLeft := int64(-1)
	if bl.maxDaily != nil {
		left := *bl.maxDaily - usedToday
		if left < granted {
			granted = left
		}
		if granted < 0 {
			granted = 0
		}
		dailyLeft = *bl.maxDaily - usedToday - granted
	}
	if granted <= 0 {
		return nil, apperrors.New(429, "MOTO_WALLET_BONUS_EXHAUSTED", "Bạn đã nhận hết thưởng loại này hôm nay.")
	}

	var newCoins int64
	if err := tx.QueryRow(c.Context(), `UPDATE wallets SET coins = coins + $1, updated_at = NOW() WHERE user_id = $2 RETURNING coins`, granted, userID).Scan(&newCoins); err != nil {
		return nil, apperrors.ErrInternal
	}
	if _, err := tx.Exec(c.Context(), `
		INSERT INTO coin_transactions (user_id, delta, balance_after, reason, ref, idempotency_key)
		VALUES ($1,$2,$3,'bonus',$4,$5)`, userID, granted, newCoins, reason, nullableString(idemKey)); err != nil {
		if workspaces.IsUniqueViolation(err) {
			return nil, apperrors.New(409, "MOTO_REQUEST_IN_PROGRESS", "Yêu cầu đang được xử lý, vui lòng thử lại.")
		}
		return nil, apperrors.ErrInternal
	}
	if _, err := tx.Exec(c.Context(), `
		INSERT INTO bonus_usage (user_id, reason, day, amount) VALUES ($1,$2,$3,$4)
		ON CONFLICT (user_id, reason, day) DO UPDATE SET amount = bonus_usage.amount + EXCLUDED.amount`,
		userID, reason, day, granted); err != nil {
		return nil, apperrors.ErrInternal
	}

	if dailyLeft < 0 {
		dailyLeft = 0
	}
	return map[string]interface{}{"coins": newCoins, "granted": granted, "daily_left": dailyLeft}, nil
}
