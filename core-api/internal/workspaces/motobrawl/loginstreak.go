// Package motobrawl (loginstreak.go) — Sự kiện "Đăng nhập liên tục 7 ngày": TOUCH_LOGIN_STREAK/
// GET_LOGIN_STREAK (56-57 trong motobrawl_api_orders_batch3.md). login_streaks cùng cấu trúc
// last_day DATE như checkins (checkin.go) để tái dùng đúng cách so sánh "hôm qua/hôm nay"
// (todayVN()), nhưng khác checkin ở việc KHÔNG báo lỗi khi gọi TOUCH nhiều lần trong cùng ngày
// (chỉ trả về trạng thái hiện tại) và chuỗi tự reset về 0 ngay khi đạt mốc (target_days).
// Quà đến bằng mail (mails, source='system') — người chơi nhận qua CLAIM_MAIL như mọi quà khác,
// KHÔNG cộng thẳng vào ví (grantReward không được dùng ở đây).
package motobrawl

import (
	"encoding/json"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/jackc/pgx/v5"

	apperrors "dev1002-api-center/core-api/internal/errors"
	"dev1002-api-center/core-api/internal/workspaces"
)

var errLoginStreakDisabled = apperrors.New(409, "MOTO_LOGIN_STREAK_DISABLED", "Sự kiện chưa mở.")

func init() {
	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "TOUCH_LOGIN_STREAK", HTTPMethod: "POST", RoutePath: "/events/login-streak",
		Description: "Ghi nhận 'hôm nay đã vào game'; tự gửi thư thưởng khi chuỗi đạt mốc (mặc định 7 ngày).",
		AuthLevel:   "APP_SIGN_USER_JWT", RequireUserJWT: true,
		SuccessSample: map[string]interface{}{
			"streak": 3, "target": 7, "counted_today": true, "first_today": true,
			"reward": map[string]interface{}{"coins": 200}, "rewarded": false, "mail_id": nil,
			"cycles_done": 0, "resets_at": "2026-12-08T17:00:00Z",
		},
		BusinessErrors: []workspaces.BusinessError{
			{Code: "MOTO_LOGIN_STREAK_DISABLED", HTTPStatus: 409, Message: "Sự kiện chưa mở."},
		},
		Changelog: []workspaces.ChangelogEntry{{Version: "1.0.0", Date: "2026-12-08", Note: "Khởi tạo sự kiện đăng nhập liên tục."}},
		Handler:   handleTouchLoginStreak,
	})

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "GET_LOGIN_STREAK", HTTPMethod: "GET", RoutePath: "/events/login-streak",
		Description: "Trạng thái chuỗi đăng nhập hiện tại, chỉ để vẽ giao diện — không ghi nhận gì.",
		AuthLevel:   "APP_SIGN_USER_JWT", RequireUserJWT: true,
		SuccessSample: map[string]interface{}{
			"enabled": true, "streak": 3, "target": 7, "counted_today": true,
			"reward": map[string]interface{}{"coins": 200}, "cycles_done": 0, "resets_at": "2026-12-08T17:00:00Z",
		},
		Changelog: []workspaces.ChangelogEntry{{Version: "1.0.0", Date: "2026-12-08", Note: "Khởi tạo sự kiện đăng nhập liên tục."}},
		Handler:   handleGetLoginStreak,
	})
}

type loginStreakConfig struct {
	Enabled        bool   `json:"enabled"`
	TargetDays     int    `json:"target_days"`
	RewardCoins    int64  `json:"reward_coins"`
	MailTitle      string `json:"mail_title"`
	MailBody       string `json:"mail_body"`
	MailExpireDays int    `json:"mail_expire_days"`
}

func loadLoginStreakConfig(c *fiber.Ctx, tx pgx.Tx) (loginStreakConfig, *apperrors.AppError) {
	cfg := loginStreakConfig{
		Enabled: true, TargetDays: 7, RewardCoins: 200,
		MailTitle: "Quà đăng nhập 7 ngày", MailBody: "Cảm ơn bạn đã vào game 7 ngày liên tục.",
		MailExpireDays: 30,
	}
	var raw []byte
	err := tx.QueryRow(c.Context(), `SELECT value FROM app_config WHERE key = 'login_streak'`).Scan(&raw)
	if err != nil && err != pgx.ErrNoRows {
		return cfg, apperrors.ErrInternal
	}
	if err == nil {
		_ = json.Unmarshal(raw, &cfg)
	}
	return cfg, nil
}

// loginStreakResetsAt: thời điểm (UTC thật) sang ngày VN mới kế tiếp — today là mốc ngày VN hiện
// tại theo khung giờ "lệch +7h" của todayVN() (00:00 VN mang nhãn UTC), nên 00:00 VN ngày mai =
// 17:00 UTC CÙNG ngày today.
func loginStreakResetsAt(today time.Time) time.Time {
	return today.Add(17 * time.Hour)
}

func handleTouchLoginStreak(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	userID := currentUserID(c)
	cfg, aerr := loadLoginStreakConfig(c, tx)
	if aerr != nil {
		return nil, aerr
	}
	if !cfg.Enabled {
		return nil, errLoginStreakDisabled
	}

	today := todayVN()
	yesterday := today.AddDate(0, 0, -1)
	resetsAt := loginStreakResetsAt(today)

	var streak, cyclesDone int
	var lastDay *time.Time
	err := tx.QueryRow(c.Context(), `SELECT streak, last_day, cycles_done FROM login_streaks WHERE user_id = $1 FOR UPDATE`, userID).Scan(&streak, &lastDay, &cyclesDone)
	if err != nil && err != pgx.ErrNoRows {
		return nil, apperrors.ErrInternal
	}

	if lastDay != nil && lastDay.Equal(today) {
		return map[string]interface{}{
			"streak": streak, "target": cfg.TargetDays, "counted_today": true, "first_today": false,
			"reward": map[string]interface{}{"coins": cfg.RewardCoins}, "rewarded": false, "mail_id": nil,
			"cycles_done": cyclesDone, "resets_at": resetsAt,
		}, nil
	}

	newStreak := 1
	if lastDay != nil && lastDay.Equal(yesterday) {
		newStreak = streak + 1
	}

	reportedStreak := newStreak
	dbStreak := newStreak
	newCyclesDone := cyclesDone
	rewarded := false
	var mailID *string

	if newStreak >= cfg.TargetDays {
		expiresAt := time.Now().UTC().AddDate(0, 0, cfg.MailExpireDays)
		var id string
		if err := tx.QueryRow(c.Context(), `
			INSERT INTO mails (user_id, title, body, coins, items, source, expires_at, created_by)
			VALUES ($1,$2,$3,$4,'[]','system',$5,'system:login_streak') RETURNING id`,
			userID, cfg.MailTitle, nullableString(cfg.MailBody), cfg.RewardCoins, expiresAt).Scan(&id); err != nil {
			return nil, apperrors.ErrInternal
		}
		mailID = &id
		rewarded = true
		dbStreak = 0
		newCyclesDone = cyclesDone + 1
	}

	if _, err := tx.Exec(c.Context(), `
		INSERT INTO login_streaks (user_id, streak, last_day, cycles_done, updated_at) VALUES ($1,$2,$3,$4,NOW())
		ON CONFLICT (user_id) DO UPDATE SET streak = $2, last_day = $3, cycles_done = $4, updated_at = NOW()`,
		userID, dbStreak, today, newCyclesDone); err != nil {
		return nil, apperrors.ErrInternal
	}

	return map[string]interface{}{
		"streak": reportedStreak, "target": cfg.TargetDays, "counted_today": true, "first_today": true,
		"reward": map[string]interface{}{"coins": cfg.RewardCoins}, "rewarded": rewarded, "mail_id": mailID,
		"cycles_done": newCyclesDone, "resets_at": resetsAt,
	}, nil
}

func handleGetLoginStreak(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	userID := currentUserID(c)
	cfg, aerr := loadLoginStreakConfig(c, tx)
	if aerr != nil {
		return nil, aerr
	}

	today := todayVN()
	yesterday := today.AddDate(0, 0, -1)
	resetsAt := loginStreakResetsAt(today)

	var streak, cyclesDone int
	var lastDay *time.Time
	err := tx.QueryRow(c.Context(), `SELECT streak, last_day, cycles_done FROM login_streaks WHERE user_id = $1`, userID).Scan(&streak, &lastDay, &cyclesDone)
	if err != nil && err != pgx.ErrNoRows {
		return nil, apperrors.ErrInternal
	}

	countedToday := lastDay != nil && lastDay.Equal(today)
	effectiveStreak := streak
	if lastDay == nil {
		effectiveStreak = 0
	} else if !countedToday && !lastDay.Equal(yesterday) {
		// Chuỗi đã đứt (bỏ lỡ >1 ngày) và hôm nay chưa gọi TOUCH — hiện 0 ngay trên GET, dù DB
		// vẫn còn giữ giá trị cũ cho tới lần TOUCH kế tiếp mới ghi đè (yêu cầu order #57).
		effectiveStreak = 0
	}

	return map[string]interface{}{
		"enabled": cfg.Enabled, "streak": effectiveStreak, "target": cfg.TargetDays, "counted_today": countedToday,
		"reward": map[string]interface{}{"coins": cfg.RewardCoins}, "cycles_done": cyclesDone, "resets_at": resetsAt,
	}, nil
}
