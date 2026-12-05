// Package motobrawl (checkin.go) — Nhóm Điểm danh: GET_CHECKIN, DAILY_CHECKIN (35-36 trong
// motobrawl_api_orders_batch2.md). Chuỗi điểm danh (streak) lặp theo chu kỳ 7 ngày
// (checkin_rewards.day 1-7); điểm danh ngày hôm nay (VN, UTC+7) cách ngày gần nhất > 1 ngày thì
// reset chuỗi về 1, liên tiếp hôm qua thì +1, bỏ lỡ nhiều ngày không "trừ" gì thêm ngoài reset.
package motobrawl

import (
	"encoding/json"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/jackc/pgx/v5"

	apperrors "dev1002-api-center/core-api/internal/errors"
	"dev1002-api-center/core-api/internal/workspaces"
)

var errCheckinAlreadyDone = apperrors.New(409, "MOTO_CHECKIN_ALREADY_DONE", "Bạn đã điểm danh hôm nay rồi.")

func init() {
	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "GET_CHECKIN", HTTPMethod: "GET", RoutePath: "/checkin",
		Description: "Trạng thái điểm danh: chuỗi ngày hiện tại, đã điểm danh hôm nay chưa, và toàn bộ bảng thưởng 7 ngày.",
		AuthLevel:   "APP_SIGN_USER_JWT", RequireUserJWT: true,
		SuccessSample: map[string]interface{}{
			"streak": 3, "claimed_today": false, "next_day": 4,
			"rewards": []interface{}{map[string]interface{}{"day": 1, "coins": 100, "items": []interface{}{}}},
		},
		Changelog: []workspaces.ChangelogEntry{{Version: "1.0.0", Date: "2026-12-05", Note: "Khởi tạo trạng thái điểm danh."}},
		Handler:   handleGetCheckin,
	})

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "DAILY_CHECKIN", HTTPMethod: "POST", RoutePath: "/checkin/claim",
		Description: "Điểm danh ngày hôm nay, nhận thưởng tương ứng với ngày trong chuỗi 7 ngày.",
		AuthLevel:   "APP_SIGN_USER_JWT", RequireUserJWT: true,
		SuccessSample: map[string]interface{}{
			"streak": 4, "day": 4, "coins": 13200, "items": []interface{}{},
		},
		BusinessErrors: []workspaces.BusinessError{
			{Code: "MOTO_CHECKIN_ALREADY_DONE", HTTPStatus: 409, Message: "Bạn đã điểm danh hôm nay rồi."},
		},
		Changelog: []workspaces.ChangelogEntry{{Version: "1.0.0", Date: "2026-12-05", Note: "Khởi tạo điểm danh."}},
		Handler:   handleDailyCheckin,
	})
}

func checkinDayIndex(streak int) int {
	return ((streak - 1) % 7) + 1
}

func loadCheckinRewards(c *fiber.Ctx, tx pgx.Tx) ([]map[string]interface{}, error) {
	rows, err := tx.Query(c.Context(), `SELECT day, coins, items FROM checkin_rewards ORDER BY day ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	rewards := []map[string]interface{}{}
	for rows.Next() {
		var day, coins int
		var itemsRaw []byte
		if err := rows.Scan(&day, &coins, &itemsRaw); err != nil {
			return nil, err
		}
		var items []interface{}
		_ = json.Unmarshal(itemsRaw, &items)
		rewards = append(rewards, map[string]interface{}{"day": day, "coins": coins, "items": items})
	}
	return rewards, nil
}

func handleGetCheckin(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	userID := currentUserID(c)
	today := todayVN()

	var streak int
	var lastDay *time.Time
	err := tx.QueryRow(c.Context(), `SELECT streak, last_day FROM checkins WHERE user_id = $1`, userID).Scan(&streak, &lastDay)
	if err != nil && err != pgx.ErrNoRows {
		return nil, apperrors.ErrInternal
	}

	claimedToday := lastDay != nil && lastDay.Equal(today)
	nextStreak := streak + 1
	if lastDay == nil || !lastDay.Equal(today.AddDate(0, 0, -1)) {
		if !claimedToday {
			nextStreak = 1
		}
	}
	nextDay := checkinDayIndex(nextStreak)
	if claimedToday {
		nextDay = checkinDayIndex(streak)
	}

	rewards, err := loadCheckinRewards(c, tx)
	if err != nil {
		return nil, apperrors.ErrInternal
	}

	return map[string]interface{}{
		"streak": streak, "claimed_today": claimedToday, "next_day": nextDay, "rewards": rewards,
	}, nil
}

func handleDailyCheckin(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	userID := currentUserID(c)
	today := todayVN()
	yesterday := today.AddDate(0, 0, -1)

	var streak int
	var lastDay *time.Time
	err := tx.QueryRow(c.Context(), `SELECT streak, last_day FROM checkins WHERE user_id = $1`, userID).Scan(&streak, &lastDay)
	if err != nil && err != pgx.ErrNoRows {
		return nil, apperrors.ErrInternal
	}
	if lastDay != nil && lastDay.Equal(today) {
		return nil, errCheckinAlreadyDone
	}

	newStreak := 1
	if lastDay != nil && lastDay.Equal(yesterday) {
		newStreak = streak + 1
	}
	dayIndex := checkinDayIndex(newStreak)

	var coins int64
	var itemsRaw []byte
	row := tx.QueryRow(c.Context(), `SELECT coins, items FROM checkin_rewards WHERE day = $1`, dayIndex)
	if err := row.Scan(&coins, &itemsRaw); err != nil {
		return nil, apperrors.ErrInternal
	}

	tag, err := tx.Exec(c.Context(), `
		INSERT INTO checkins (user_id, streak, last_day) VALUES ($1,$2,$3)
		ON CONFLICT (user_id) DO UPDATE SET streak = $2, last_day = $3
		WHERE checkins.last_day IS NULL OR checkins.last_day < $3`, userID, newStreak, today)
	if err != nil {
		return nil, apperrors.ErrInternal
	}
	if tag.RowsAffected() == 0 {
		return nil, errCheckinAlreadyDone
	}

	var rawItems []interface{}
	_ = json.Unmarshal(itemsRaw, &rawItems)
	items := parseRewardItems(rawItems)

	newCoins, _, resultItems, aerr := grantReward(c, tx, userID, "checkin", "checkin", coins, items)
	if aerr != nil {
		return nil, aerr
	}
	return map[string]interface{}{"streak": newStreak, "day": dayIndex, "coins": newCoins, "items": resultItems}, nil
}
