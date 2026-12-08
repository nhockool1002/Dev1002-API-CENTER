// Package motobrawl (wallet2.go) — Nhóm Ví: GET_WALLET_HISTORY (đợt 2), SPEND_COINS/CLAIM_BONUS
// (đợt 3, motobrawl_api_orders_batch3.md #25-26 — THAY HẲN bản đợt 2, không phải mở rộng).
//
// SPEND_COINS (đợt 3): mỗi "reason" có mức xu CỐ ĐỊNH/khoảng xu đúng theo mô tả game v97
// (spendRules bên dưới) — không còn đọc bonus_limits/bonus_usage kiểu "trần xu mỗi lần/mỗi
// ngày" như đợt 2 nữa (đợt 3 không yêu cầu trần ngày cho SPEND_COINS).
//
// CLAIM_BONUS (đợt 3): máy chủ tự tính xu theo reason (không nhận amount từ game) — tour_stage/
// cup_prize vẫn dùng bonus_limits/bonus_usage nhưng đổi ý nghĩa: max_daily giờ là SỐ LẦN tối đa
// mỗi ngày (không phải tổng xu), bonus_usage.amount lưu 1 mỗi lần gọi thành công (xem seed-data).
// photo đổi hẳn sang thưởng 1 LẦN DUY NHẤT mỗi địa danh/tài khoản (bảng photo_bonus_claims mới,
// routes.go) thay vì trần theo ngày — reason pickup/consolation của đợt 2 bị bỏ (đã dời sang
// SUBMIT_RESULT, xem ghi chú #26 trong batch3; CẦN NGƯỜI DÙNG XÁC NHẬN LẠI — xem báo cáo).
//
// Ghi vào coin_transactions với reason chung ('spend'/'bonus') và lưu reason con vào cột "ref"
// (thêm ở routes.go) — khớp đúng mẫu reason của GET_WALLET_HISTORY (buy, sell, upgrade,
// race_reward, spend, bonus, task, checkin, tournament, event, mail, admin).
package motobrawl

import (
	"strconv"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/jackc/pgx/v5"

	apperrors "dev1002-api-center/core-api/internal/errors"
	"dev1002-api-center/core-api/internal/workspaces"
)

var (
	errWalletPhotoClaimed   = apperrors.New(409, "MOTO_WALLET_PHOTO_CLAIMED", "Bạn đã nhận thưởng ở địa danh này.")
	errWalletBonusExhausted = apperrors.New(429, "MOTO_WALLET_BONUS_EXHAUSTED", "Vượt hạn mức trong ngày của loại thưởng.")
	errWalletBonusInvalid   = apperrors.New(422, "MOTO_WALLET_BONUS_INVALID", "Dữ liệu thưởng không hợp lệ.")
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
		Description: "Trừ xu cho các khoản chi trong lúc chơi không phải mua vật phẩm (đổ xăng, cứu hộ, vá lốp, thuê phòng nghỉ, ăn uống — chế độ Phượt).",
		AuthLevel:   "APP_SIGN_USER_JWT", RequireUserJWT: true,
		RequestSchema: []workspaces.ParamSpec{
			{Name: "reason", In: "body", Type: "string", Required: true, Enum: []string{"fuel", "fuel_rescue", "tyre", "rest", "meal"}},
			{Name: "amount", In: "body", Type: "number", Required: true},
			{Name: "ref", In: "body", Type: "string", MaxLength: 40},
		},
		SuccessSample: map[string]interface{}{"coins": 12440, "spent": 60},
		BusinessErrors: []workspaces.BusinessError{
			{Code: "MOTO_SHOP_INSUFFICIENT_COINS", HTTPStatus: 402, Message: "Không đủ xu."},
			{Code: "MOTO_WALLET_LIMIT_EXCEEDED", HTTPStatus: 422, Message: "Số xu không hợp lệ."},
		},
		Changelog: []workspaces.ChangelogEntry{
			{Version: "1.0.0", Date: "2026-12-05", Note: "Khởi tạo trừ xu chi phí."},
			{Version: "2.0.0", Date: "2026-12-08", Note: "Thay hẳn danh sách reason + mức xu cho khớp game v97 (fuel/fuel_rescue/tyre/rest/meal); bỏ trần theo ngày."},
		},
		Handler: handleSpendCoins,
	})

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "CLAIM_BONUS", HTTPMethod: "POST", RoutePath: "/wallet/bonus",
		Description: "Cộng thưởng ngoài kết quả đua (hoàn thành chặng Phượt, check-in ảnh, giải cúp) — máy chủ tự tính xu theo reason, không nhận số xu từ game.",
		AuthLevel:   "APP_SIGN_USER_JWT", RequireUserJWT: true,
		RequestSchema: []workspaces.ParamSpec{
			{Name: "reason", In: "body", Type: "string", Required: true, Enum: []string{"tour_stage", "photo", "cup_prize"}},
			{Name: "ref", In: "body", Type: "string", Required: true, MaxLength: 60},
			{Name: "rank", In: "body", Type: "number"},
		},
		SuccessSample: map[string]interface{}{"coins": 12600, "granted": 120, "reason": "tour_stage"},
		BusinessErrors: []workspaces.BusinessError{
			{Code: "MOTO_WALLET_PHOTO_CLAIMED", HTTPStatus: 409, Message: "Bạn đã nhận thưởng ở địa danh này."},
			{Code: "MOTO_WALLET_BONUS_EXHAUSTED", HTTPStatus: 429, Message: "Vượt hạn mức trong ngày của loại thưởng."},
			{Code: "MOTO_WALLET_BONUS_INVALID", HTTPStatus: 422, Message: "Dữ liệu thưởng không hợp lệ."},
		},
		Changelog: []workspaces.ChangelogEntry{
			{Version: "1.0.0", Date: "2026-12-05", Note: "Khởi tạo thưởng nhỏ trong lúc chơi."},
			{Version: "2.0.0", Date: "2026-12-08", Note: "Thay hẳn: máy chủ tự tính xu theo reason (tour_stage/photo/cup_prize); bỏ pickup/consolation; photo đổi sang thưởng 1 lần/địa danh."},
		},
		Handler: handleClaimBonus,
	})
}

// spendRule mô tả mức xu hợp lệ cho 1 "reason" của SPEND_COINS: [min, max], step (bội số —
// 1 nghĩa là không ràng buộc bội số ngoài việc nằm trong [min,max]; min==max nghĩa là mức cố định).
type spendRule struct {
	min, max, step int64
}

var spendRules = map[string]spendRule{
	"fuel":        {5, 120, 5},
	"fuel_rescue": {150, 150, 1},
	"tyre":        {50, 50, 1},
	"rest":        {100, 100, 1},
	"meal":        {60, 60, 1},
}

func validSpendAmount(reason string, amount int64) bool {
	r, ok := spendRules[reason]
	if !ok {
		return false
	}
	if amount < r.min || amount > r.max {
		return false
	}
	return (amount-r.min)%r.step == 0
}

// cupPrizeBase là mức thưởng ĐẦY ĐỦ (hạng 1) của từng cúp; hạng 2 = 50%, hạng 3 = 25% (xem
// Order Format #26 đợt 3). Hạng 4 trở xuống không có thưởng — không có trong RequestSchema
// (rank chỉ nhận 1-3) nên không cần nhánh riêng.
var cupPrizeBase = map[string]int64{"dong": 600, "bac": 1200, "vang": 2500}

var rankPct = map[int]int64{1: 100, 2: 50, 3: 25}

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
	if !validSpendAmount(reason, amount) {
		return nil, apperrors.New(422, "MOTO_WALLET_LIMIT_EXCEEDED", "Số xu không hợp lệ.")
	}

	if hit, err := findIdempotentCoinTx(c, tx, userID, idemKey, "spend"); err != nil {
		return nil, apperrors.ErrInternal
	} else if hit {
		var coins, spent int64
		_ = tx.QueryRow(c.Context(), `SELECT coins FROM wallets WHERE user_id = $1`, userID).Scan(&coins)
		_ = tx.QueryRow(c.Context(), `SELECT COALESCE(-delta,0) FROM coin_transactions WHERE user_id=$1 AND idempotency_key=$2 AND reason='spend'`, userID, idemKey).Scan(&spent)
		return map[string]interface{}{"coins": coins, "spent": spent}, nil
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
	_ = ref // ref chỉ là mã tham chiếu hiển thị/đối soát (VD "dalat:3") — không có cột riêng, không ảnh hưởng tính toán.

	return map[string]interface{}{"coins": newCoins, "spent": amount}, nil
}

func handleClaimBonus(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	userID := currentUserID(c)
	reason := stringField(body, "reason")
	ref := stringField(body, "ref")
	rankF, rankPresent := numberField(body, "rank")
	rank := int(rankF)
	idemKey := c.Get("Idempotency-Key")

	var granted int64
	switch reason {
	case "tour_stage":
		granted = 120
	case "photo":
		granted = 100
	case "cup_prize":
		base, ok := cupPrizeBase[ref]
		pct, pctOk := rankPct[rank]
		if !ok || !rankPresent || !pctOk {
			return nil, errWalletBonusInvalid
		}
		granted = base * pct / 100
	default:
		return nil, errWalletBonusInvalid
	}

	if hit, err := findIdempotentCoinTx(c, tx, userID, idemKey, "bonus"); err != nil {
		return nil, apperrors.ErrInternal
	} else if hit {
		var coins, grantedHit int64
		_ = tx.QueryRow(c.Context(), `SELECT coins FROM wallets WHERE user_id = $1`, userID).Scan(&coins)
		_ = tx.QueryRow(c.Context(), `SELECT COALESCE(delta,0) FROM coin_transactions WHERE user_id=$1 AND idempotency_key=$2 AND reason='bonus'`, userID, idemKey).Scan(&grantedHit)
		return map[string]interface{}{"coins": coins, "granted": grantedHit, "reason": reason}, nil
	}

	// photo: thưởng 1 LẦN DUY NHẤT mỗi địa danh/tài khoản (không theo ngày) — chính dòng insert
	// này là khoá chống nhận trùng (unique (user_id, location)), không cần bonus_limits/bonus_usage.
	if reason == "photo" {
		if _, err := tx.Exec(c.Context(), `INSERT INTO photo_bonus_claims (user_id, location) VALUES ($1,$2)`, userID, ref); err != nil {
			if workspaces.IsUniqueViolation(err) {
				return nil, errWalletPhotoClaimed
			}
			return nil, apperrors.ErrInternal
		}
	}

	// tour_stage/cup_prize: trần SỐ LẦN mỗi ngày (không phải trần xu) — tái dùng bonus_limits
	// (kind=earn, max_daily=số lần) + bonus_usage (amount=1 mỗi lần gọi thành công, xem seed-data).
	day := todayVN()
	if reason == "tour_stage" || reason == "cup_prize" {
		bl, aerr := loadBonusLimit(c, tx, reason, "earn")
		if aerr != nil {
			return nil, aerr
		}
		if bl.maxDaily != nil {
			var usedToday int64
			if err := tx.QueryRow(c.Context(), `SELECT COALESCE(amount,0) FROM bonus_usage WHERE user_id=$1 AND reason=$2 AND day=$3`, userID, reason, day).Scan(&usedToday); err != nil && err != pgx.ErrNoRows {
				return nil, apperrors.ErrInternal
			}
			if usedToday+1 > *bl.maxDaily {
				return nil, errWalletBonusExhausted
			}
		}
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
	if reason == "tour_stage" || reason == "cup_prize" {
		if _, err := tx.Exec(c.Context(), `
			INSERT INTO bonus_usage (user_id, reason, day, amount) VALUES ($1,$2,$3,1)
			ON CONFLICT (user_id, reason, day) DO UPDATE SET amount = bonus_usage.amount + 1`,
			userID, reason, day); err != nil {
			return nil, apperrors.ErrInternal
		}
	}

	return map[string]interface{}{"coins": newCoins, "granted": granted, "reason": reason}, nil
}
