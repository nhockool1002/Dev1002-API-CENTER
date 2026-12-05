// Package motobrawl (events.go) — Nhóm Sự kiện: GET_EVENTS, GET_EVENT, CLAIM_EVENT_REWARD
// (42-44 trong motobrawl_api_orders_batch2.md). Hiệu ứng coin_multiplier/shop_discount_pct do
// eventsengine.go áp dụng tự động trong SUBMIT_RESULT; API ở đây chỉ hiển thị + nhận quà mốc
// điểm (type=points). Cho nhận quà thêm 3 ngày sau khi sự kiện kết thúc (mục 6 #44).
package motobrawl

import (
	"encoding/json"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/jackc/pgx/v5"

	apperrors "dev1002-api-center/core-api/internal/errors"
	"dev1002-api-center/core-api/internal/workspaces"
)

const eventClaimGraceDays = 3

var (
	errEventNotFound         = apperrors.New(404, "MOTO_EVENT_NOT_FOUND", "Không tìm thấy sự kiện.")
	errEventMilestoneNotYet  = apperrors.New(409, "MOTO_EVENT_MILESTONE_NOT_REACHED", "Bạn chưa đạt mốc này.")
	errEventMilestoneClaimed = apperrors.New(409, "MOTO_EVENT_MILESTONE_CLAIMED", "Bạn đã nhận quà này rồi.")
	errEventClaimExpired     = apperrors.New(410, "MOTO_EVENT_CLAIM_EXPIRED", "Sự kiện đã kết thúc.")
)

func init() {
	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "GET_EVENTS", HTTPMethod: "GET", RoutePath: "/events",
		Description: "Danh sách sự kiện có thời hạn đang chạy và sắp chạy (nhân xu, giảm giá, tích điểm đổi quà).",
		AuthLevel:   "APP_SIGN",
		RequestSchema: []workspaces.ParamSpec{
			{Name: "status", In: "query", Type: "string", Enum: []string{"upcoming", "active"}},
		},
		SuccessSample: map[string]interface{}{
			"server_time": "2026-12-05T08:00:00Z",
			"events": []interface{}{map[string]interface{}{
				"event_id": "e_xmas26", "name": "Giáng sinh trên phố", "type": "points",
				"starts_at": "2026-12-20T00:00:00Z", "ends_at": "2026-12-27T16:59:59Z", "banner": "Đua nhận tuần lộc!",
				"effects":    map[string]interface{}{"coin_multiplier": 2, "shop_discount_pct": 0, "featured_map": "elephant"},
				"milestones": []interface{}{map[string]interface{}{"points": 100, "coins": 500, "items": []interface{}{}}},
			}},
		},
		Changelog: []workspaces.ChangelogEntry{{Version: "1.0.0", Date: "2026-12-05", Note: "Khởi tạo danh sách sự kiện."}},
		Handler:   handleGetEvents,
	})

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "GET_EVENT", HTTPMethod: "GET", RoutePath: "/events/detail",
		Description: "Tiến độ của người chơi trong một sự kiện tích điểm: điểm hiện có, mốc đã đạt/đã nhận.",
		AuthLevel:   "APP_SIGN_USER_JWT", RequireUserJWT: true,
		RequestSchema: []workspaces.ParamSpec{
			{Name: "event_id", In: "query", Type: "string", Required: true},
		},
		SuccessSample: map[string]interface{}{
			"event_id": "e_xmas26", "points": 180,
			"milestones": []interface{}{
				map[string]interface{}{"points": 100, "reached": true, "claimed": true},
				map[string]interface{}{"points": 500, "reached": false, "claimed": false},
			},
			"rank": nil,
		},
		BusinessErrors: []workspaces.BusinessError{
			{Code: "MOTO_EVENT_NOT_FOUND", HTTPStatus: 404, Message: "Không tìm thấy sự kiện."},
		},
		Changelog: []workspaces.ChangelogEntry{{Version: "1.0.0", Date: "2026-12-05", Note: "Khởi tạo chi tiết sự kiện."}},
		Handler:   handleGetEvent,
	})

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "CLAIM_EVENT_REWARD", HTTPMethod: "POST", RoutePath: "/events/claim",
		Description: "Nhận quà của một mốc điểm đã đạt trong sự kiện.",
		AuthLevel:   "APP_SIGN_USER_JWT", RequireUserJWT: true,
		RequestSchema: []workspaces.ParamSpec{
			{Name: "event_id", In: "body", Type: "string", Required: true},
			{Name: "points", In: "body", Type: "number", Required: true},
		},
		SuccessSample: map[string]interface{}{"coins": 13200, "granted": map[string]interface{}{"coins": 500, "items": []interface{}{}}},
		BusinessErrors: []workspaces.BusinessError{
			{Code: "MOTO_EVENT_MILESTONE_NOT_REACHED", HTTPStatus: 409, Message: "Bạn chưa đạt mốc này."},
			{Code: "MOTO_EVENT_MILESTONE_CLAIMED", HTTPStatus: 409, Message: "Bạn đã nhận quà này rồi."},
			{Code: "MOTO_EVENT_CLAIM_EXPIRED", HTTPStatus: 410, Message: "Sự kiện đã kết thúc."},
		},
		Changelog: []workspaces.ChangelogEntry{{Version: "1.0.0", Date: "2026-12-05", Note: "Khởi tạo nhận quà sự kiện."}},
		Handler:   handleClaimEventReward,
	})
}

type eventMilestone struct {
	Points int           `json:"points"`
	Coins  int64         `json:"coins"`
	Items  []interface{} `json:"items"`
}

func eventStatus(now, startsAt, endsAt time.Time) string {
	if now.Before(startsAt) {
		return "upcoming"
	}
	if now.After(endsAt) {
		return "finished"
	}
	return "active"
}

func handleGetEvents(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	status := c.Query("status", "active")
	now := time.Now().UTC()

	rows, err := tx.Query(c.Context(), `
		SELECT event_id, name, type, starts_at, ends_at, banner, effects, milestones FROM events
		WHERE active = true ORDER BY starts_at ASC`)
	if err != nil {
		return nil, apperrors.ErrInternal
	}
	defer rows.Close()

	events := []map[string]interface{}{}
	for rows.Next() {
		var id, name, evType string
		var startsAt, endsAt time.Time
		var banner *string
		var effectsRaw, milestonesRaw []byte
		if err := rows.Scan(&id, &name, &evType, &startsAt, &endsAt, &banner, &effectsRaw, &milestonesRaw); err != nil {
			return nil, apperrors.ErrInternal
		}
		if eventStatus(now, startsAt, endsAt) != status {
			continue
		}
		var effects, milestones interface{}
		_ = json.Unmarshal(effectsRaw, &effects)
		_ = json.Unmarshal(milestonesRaw, &milestones)
		events = append(events, map[string]interface{}{
			"event_id": id, "name": name, "type": evType, "starts_at": startsAt, "ends_at": endsAt,
			"banner": banner, "effects": effects, "milestones": milestones,
		})
	}

	return map[string]interface{}{"server_time": now, "events": events}, nil
}

func loadEvent(c *fiber.Ctx, tx pgx.Tx, eventID string) (endsAt time.Time, milestonesRaw []byte, aerr *apperrors.AppError) {
	row := tx.QueryRow(c.Context(), `SELECT ends_at, milestones FROM events WHERE event_id = $1 AND active = true`, eventID)
	if err := row.Scan(&endsAt, &milestonesRaw); err != nil {
		if err == pgx.ErrNoRows {
			return time.Time{}, nil, errEventNotFound
		}
		return time.Time{}, nil, apperrors.ErrInternal
	}
	return endsAt, milestonesRaw, nil
}

func handleGetEvent(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	userID := currentUserID(c)
	eventID := c.Query("event_id")

	_, milestonesRaw, aerr := loadEvent(c, tx, eventID)
	if aerr != nil {
		return nil, aerr
	}
	var defs []eventMilestone
	_ = json.Unmarshal(milestonesRaw, &defs)

	var points int
	var claimedRaw []byte
	err := tx.QueryRow(c.Context(), `SELECT points, claimed FROM user_events WHERE event_id = $1 AND user_id = $2`, eventID, userID).Scan(&points, &claimedRaw)
	if err != nil && err != pgx.ErrNoRows {
		return nil, apperrors.ErrInternal
	}
	var claimed []int
	_ = json.Unmarshal(claimedRaw, &claimed)
	claimedSet := map[int]bool{}
	for _, p := range claimed {
		claimedSet[p] = true
	}

	milestones := []map[string]interface{}{}
	for _, m := range defs {
		milestones = append(milestones, map[string]interface{}{
			"points": m.Points, "reached": points >= m.Points, "claimed": claimedSet[m.Points],
		})
	}

	return map[string]interface{}{"event_id": eventID, "points": points, "milestones": milestones, "rank": nil}, nil
}

func handleClaimEventReward(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	userID := currentUserID(c)
	eventID := stringField(body, "event_id")
	milestonePoints := intFieldDefault(body, "points", -1)

	endsAt, milestonesRaw, aerr := loadEvent(c, tx, eventID)
	if aerr != nil {
		return nil, aerr
	}
	if time.Now().UTC().After(endsAt.AddDate(0, 0, eventClaimGraceDays)) {
		return nil, errEventClaimExpired
	}

	var defs []eventMilestone
	_ = json.Unmarshal(milestonesRaw, &defs)
	var milestone *eventMilestone
	for i := range defs {
		if defs[i].Points == milestonePoints {
			milestone = &defs[i]
			break
		}
	}
	if milestone == nil {
		return nil, errEventMilestoneNotYet
	}

	var userPoints int
	var claimedRaw []byte
	err := tx.QueryRow(c.Context(), `SELECT points, claimed FROM user_events WHERE event_id = $1 AND user_id = $2 FOR UPDATE`, eventID, userID).Scan(&userPoints, &claimedRaw)
	if err != nil {
		if err == pgx.ErrNoRows {
			return nil, errEventMilestoneNotYet
		}
		return nil, apperrors.ErrInternal
	}
	if userPoints < milestone.Points {
		return nil, errEventMilestoneNotYet
	}
	var claimed []int
	_ = json.Unmarshal(claimedRaw, &claimed)
	for _, p := range claimed {
		if p == milestonePoints {
			return nil, errEventMilestoneClaimed
		}
	}

	tag, err := tx.Exec(c.Context(), `
		UPDATE user_events SET claimed = claimed || to_jsonb($1::int) WHERE event_id = $2 AND user_id = $3 AND NOT (claimed @> to_jsonb($1::int))`,
		milestonePoints, eventID, userID)
	if err != nil {
		return nil, apperrors.ErrInternal
	}
	if tag.RowsAffected() == 0 {
		return nil, errEventMilestoneClaimed
	}

	items := parseRewardItems(milestone.Items)
	newCoins, grantedCoins, resultItems, aerr := grantReward(c, tx, userID, "event", "event", milestone.Coins, items)
	if aerr != nil {
		return nil, aerr
	}
	return map[string]interface{}{
		"coins":   newCoins,
		"granted": map[string]interface{}{"coins": grantedCoins, "items": resultItems},
	}, nil
}
