// Package motobrawl (races.go) — Nhóm Đua xe & Kỷ lục: SUBMIT_RESULT, GET_LEADERBOARD
// (16-17 trong motobrawl_api_orders.md).
package motobrawl

import (
	"encoding/json"
	"math"

	"github.com/gofiber/fiber/v2"
	"github.com/jackc/pgx/v5"

	apperrors "dev1002-api-center/core-api/internal/errors"
	"dev1002-api-center/core-api/internal/workspaces"
)

// practiceModeRewardFactor (beta-1, mục 2): chế độ Đua tự do đổi tên "Luyện tập", mọi mức thưởng
// giảm còn 30%. HIỆN mọi lần gọi POST /races đều là Luyện tập (Giải đấu dùng SUBMIT_TOURNAMENT_RESULT
// riêng ở tournaments.go, không qua đây; Phượt không gọi API này) nên áp dụng thẳng cho mọi race,
// không cần trường "mode" phân biệt (order doc để ngỏ trường này cho tương lai, chưa yêu cầu nhận).
const practiceModeRewardFactor = 0.3

var errMapNotFound = apperrors.New(404, "MOTO_RACE_MAP_NOT_FOUND", "Map không tồn tại.")
var errInvalidResult = apperrors.New(422, "MOTO_RACE_INVALID_RESULT", "Kết quả không hợp lệ.")

func init() {
	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "SUBMIT_RESULT", HTTPMethod: "POST", RoutePath: "/races",
		Description: "Gửi kết quả khi về đích — lưu lịch sử, cập nhật kỷ lục nếu tốt hơn, và cộng xu thưởng do máy chủ tự tính.",
		AuthLevel:   "APP_SIGN_USER_JWT", RequireUserJWT: true,
		RequestSchema: []workspaces.ParamSpec{
			{Name: "map_id", In: "body", Type: "string", Required: true},
			{Name: "laps", In: "body", Type: "number", Required: true},
			{Name: "racers", In: "body", Type: "number", Required: true},
			{Name: "rank", In: "body", Type: "number", Required: true},
			{Name: "time_ms", In: "body", Type: "number", Required: true},
			{Name: "kos", In: "body", Type: "number", Required: true},
			{Name: "missions_done", In: "body", Type: "array"},
			{Name: "bike_id", In: "body", Type: "string", Required: true},
			{Name: "build", In: "body", Type: "string", Required: true, MaxLength: 20},
		},
		SuccessSample: map[string]interface{}{"race_id": "uuid", "is_best": true, "best_time_ms": 241530, "position": 12, "coins_earned": 480, "coins": 12980},
		BusinessErrors: []workspaces.BusinessError{
			{Code: "MOTO_RACE_INVALID_RESULT", HTTPStatus: 422, Message: "Kết quả không hợp lệ."},
			{Code: "MOTO_RACE_MAP_NOT_FOUND", HTTPStatus: 404, Message: "Map không tồn tại."},
		},
		Changelog: []workspaces.ChangelogEntry{{Version: "1.0.0", Date: "2026-12-05", Note: "Khởi tạo gửi kết quả đua."}},
		Handler:   handleSubmitResult,
	})

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "GET_LEADERBOARD", HTTPMethod: "GET", RoutePath: "/leaderboard",
		Description: "Lấy bảng xếp hạng thời gian tốt nhất của 1 map (mỗi người chơi chỉ 1 dòng — thời gian tốt nhất).",
		AuthLevel:   "APP_SIGN",
		RequestSchema: []workspaces.ParamSpec{
			{Name: "map_id", In: "query", Type: "string", Required: true},
			{Name: "laps", In: "query", Type: "number"},
			{Name: "limit", In: "query", Type: "number"},
		},
		SuccessSample: map[string]interface{}{"map_id": "elephant", "laps": 2, "entries": []interface{}{
			map[string]interface{}{"position": 1, "display_name": "Kang", "time_ms": 241530, "bike_id": "m_sr", "created_at": "2026-12-04T16:20:00Z"},
		}},
		BusinessErrors: []workspaces.BusinessError{
			{Code: "MOTO_RACE_MAP_NOT_FOUND", HTTPStatus: 404, Message: "Map không tồn tại."},
		},
		Changelog: []workspaces.ChangelogEntry{{Version: "1.0.0", Date: "2026-12-05", Note: "Khởi tạo bảng xếp hạng."}},
		Handler:   handleGetLeaderboard,
	})
}

type mapRow struct {
	mapID       string
	name        string
	defaultLaps int
	lapLengthM  int
	minLapMs    int
	active      bool
}

func loadMap(c *fiber.Ctx, tx pgx.Tx, mapID string) (*mapRow, *apperrors.AppError) {
	var m mapRow
	row := tx.QueryRow(c.Context(), `SELECT map_id, name, default_laps, lap_length_m, min_lap_ms, active FROM maps WHERE map_id = $1`, mapID)
	if err := row.Scan(&m.mapID, &m.name, &m.defaultLaps, &m.lapLengthM, &m.minLapMs, &m.active); err != nil {
		if err == pgx.ErrNoRows {
			return nil, errMapNotFound
		}
		return nil, apperrors.ErrInternal
	}
	if !m.active {
		return nil, errMapNotFound
	}
	return &m, nil
}

// calcCoinsEarned là công thức XU THƯỞNG TẠM THỜI (placeholder) — đội game sẽ gửi công thức
// thật kèm dữ liệu maps/items (xem ghi chú #16 motobrawl_api_orders.md: "Công thức xu thưởng
// ... đội game sẽ gửi kèm"). Dễ thay thế: chỉ cần sửa hàm này, không đụng phần giao dịch/khoá xu.
func calcCoinsEarned(rank, racers, kos, missionsDone int) int {
	positionBonus := maxInt(0, racers-rank+1) * 50
	koBonus := kos * 10
	missionBonus := missionsDone * 100
	return positionBonus + koBonus + missionBonus
}

func handleSubmitResult(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	userID := currentUserID(c)
	mapID := stringField(body, "map_id")
	laps := intFieldDefault(body, "laps", 0)
	racers := intFieldDefault(body, "racers", 0)
	rank := intFieldDefault(body, "rank", 0)
	timeMs := intFieldDefault(body, "time_ms", 0)
	kos := intFieldDefault(body, "kos", 0)
	bikeID := stringField(body, "bike_id")
	build := stringField(body, "build")
	idemKey := c.Get("Idempotency-Key")

	missions := []string{}
	if raw, ok := body["missions_done"].([]interface{}); ok {
		for _, v := range raw {
			if s, ok := v.(string); ok {
				missions = append(missions, s)
			}
		}
	}

	if laps < 1 || laps > 20 || racers < 2 || racers > 20 || rank < 1 || rank > racers ||
		timeMs <= 0 || kos < 0 || kos > 200 || len(missions) > 3 || bikeID == "" || build == "" {
		return nil, errInvalidResult
	}

	if idemKey != "" {
		var raceID string
		err := tx.QueryRow(c.Context(), `SELECT id FROM races WHERE user_id = $1 AND idempotency_key = $2`, userID, idemKey).Scan(&raceID)
		if err == nil {
			return submitResultResponse(c, tx, userID, raceID, mapID, laps)
		}
	}

	m, aerr := loadMap(c, tx, mapID)
	if aerr != nil {
		return nil, aerr
	}
	if timeMs < m.minLapMs*laps {
		return nil, errInvalidResult
	}

	missionsJSON, _ := json.Marshal(missions)
	coinsEarned := calcCoinsEarned(rank, racers, kos, len(missions))
	multiplier, aerr := activeCoinMultiplier(c, tx)
	if aerr != nil {
		return nil, aerr
	}
	coinsEarned *= multiplier
	coinsEarned = int(math.Round(float64(coinsEarned) * practiceModeRewardFactor))

	var raceID string
	row := tx.QueryRow(c.Context(), `
		INSERT INTO races (user_id, map_id, laps, racers, rank, time_ms, kos, missions_done, bike_id, build, coins_earned, idempotency_key)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12) RETURNING id`,
		userID, mapID, laps, racers, rank, timeMs, kos, missionsJSON, bikeID, build, coinsEarned, nullableString(idemKey))
	if err := row.Scan(&raceID); err != nil {
		if workspaces.IsUniqueViolation(err) {
			return nil, apperrors.New(409, "MOTO_REQUEST_IN_PROGRESS", "Yêu cầu đang được xử lý, vui lòng thử lại.")
		}
		return nil, apperrors.ErrInternal
	}

	var existingBest *int
	var bestRow int
	err := tx.QueryRow(c.Context(), `SELECT time_ms FROM best_times WHERE user_id = $1 AND map_id = $2 AND laps = $3`, userID, mapID, laps).Scan(&bestRow)
	if err == nil {
		existingBest = &bestRow
	} else if err != pgx.ErrNoRows {
		return nil, apperrors.ErrInternal
	}

	isBest := existingBest == nil || timeMs < *existingBest
	bestTimeMs := timeMs
	if !isBest {
		bestTimeMs = *existingBest
	}
	if isBest {
		if _, err := tx.Exec(c.Context(), `
			INSERT INTO best_times (user_id, map_id, laps, time_ms, bike_id, race_id, updated_at)
			VALUES ($1,$2,$3,$4,$5,$6,NOW())
			ON CONFLICT (user_id, map_id, laps) DO UPDATE SET
				time_ms = EXCLUDED.time_ms, bike_id = EXCLUDED.bike_id, race_id = EXCLUDED.race_id, updated_at = NOW()`,
			userID, mapID, laps, timeMs, bikeID, raceID); err != nil {
			return nil, apperrors.ErrInternal
		}
	}

	var position int
	if err := tx.QueryRow(c.Context(), `SELECT COUNT(*) + 1 FROM best_times WHERE map_id = $1 AND laps = $2 AND time_ms < $3`, mapID, laps, bestTimeMs).Scan(&position); err != nil {
		return nil, apperrors.ErrInternal
	}

	var newCoins int64
	if err := tx.QueryRow(c.Context(), `UPDATE wallets SET coins = coins + $1, updated_at = NOW() WHERE user_id = $2 RETURNING coins`, coinsEarned, userID).Scan(&newCoins); err != nil {
		return nil, apperrors.ErrInternal
	}
	if _, err := tx.Exec(c.Context(), `
		INSERT INTO coin_transactions (user_id, delta, balance_after, reason, race_id, idempotency_key)
		VALUES ($1,$2,$3,'race_reward',$4,$5)`,
		userID, coinsEarned, newCoins, raceID, nullableString(idemKey)); err != nil {
		return nil, apperrors.ErrInternal
	}

	// Đợt 2 (phụ lục mục 4 "Thay đổi cần có ở các API đợt 1"): mở map kế tiếp, cộng dồn thống kê,
	// cập nhật tiến độ nhiệm vụ, cộng điểm sự kiện đang chạy (nếu có).
	unlockedMap, aerr := applyMapProgress(c, tx, userID, mapID, rank, timeMs)
	if aerr != nil {
		return nil, aerr
	}
	snapshot, aerr := applyUserStatsFromRace(c, tx, userID, rank, kos)
	if aerr != nil {
		return nil, aerr
	}
	if _, aerr := updateTaskProgress(c, tx, userID, snapshot); aerr != nil {
		return nil, aerr
	}
	_, eventPoints, aerr := applyRacePoints(c, tx, userID, rank, kos)
	if aerr != nil {
		return nil, aerr
	}

	var unlockedMapJSON interface{}
	if unlockedMap != "" {
		unlockedMapJSON = unlockedMap
	}
	return map[string]interface{}{
		"race_id": raceID, "is_best": isBest, "best_time_ms": bestTimeMs, "position": position,
		"coins_earned": coinsEarned, "coins": newCoins, "unlocked_map": unlockedMapJSON, "event_points": eventPoints,
	}, nil
}

func submitResultResponse(c *fiber.Ctx, tx pgx.Tx, userID, raceID, mapID string, laps int) (interface{}, *apperrors.AppError) {
	var timeMs, coinsEarned int
	if err := tx.QueryRow(c.Context(), `SELECT time_ms, coins_earned FROM races WHERE id = $1`, raceID).Scan(&timeMs, &coinsEarned); err != nil {
		return nil, apperrors.ErrInternal
	}
	var bestTimeMs int
	if err := tx.QueryRow(c.Context(), `SELECT time_ms FROM best_times WHERE user_id = $1 AND map_id = $2 AND laps = $3`, userID, mapID, laps).Scan(&bestTimeMs); err != nil {
		bestTimeMs = timeMs
	}
	isBest := bestTimeMs == timeMs
	var position int
	if err := tx.QueryRow(c.Context(), `SELECT COUNT(*) + 1 FROM best_times WHERE map_id = $1 AND laps = $2 AND time_ms < $3`, mapID, laps, bestTimeMs).Scan(&position); err != nil {
		return nil, apperrors.ErrInternal
	}
	var coins int64
	if err := tx.QueryRow(c.Context(), `SELECT coins FROM wallets WHERE user_id = $1`, userID).Scan(&coins); err != nil {
		return nil, apperrors.ErrInternal
	}
	// Trả lại cùng request (Idempotency-Key trùng): unlocked_map/event_points không được lưu lại
	// theo từng race, nên trả giá trị trung lập (null / 0) ở lần gọi lặp — client đã nhận giá trị
	// thật ở lần gọi đầu tiên.
	return map[string]interface{}{
		"race_id": raceID, "is_best": isBest, "best_time_ms": bestTimeMs, "position": position,
		"coins_earned": coinsEarned, "coins": coins, "unlocked_map": nil, "event_points": 0,
	}, nil
}

func handleGetLeaderboard(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	mapID := c.Query("map_id")
	if mapID == "" {
		return nil, apperrors.New(422, "VAL_INVALID_PARAMETERS", "map_id là bắt buộc.")
	}
	m, aerr := loadMap(c, tx, mapID)
	if aerr != nil {
		return nil, aerr
	}
	laps := c.QueryInt("laps", m.defaultLaps)
	if laps < 1 || laps > 20 {
		laps = m.defaultLaps
	}
	limit := c.QueryInt("limit", 20)
	if limit < 1 || limit > 100 {
		limit = 20
	}

	rows, err := tx.Query(c.Context(), `
		SELECT u.display_name, bt.time_ms, bt.bike_id, bt.updated_at FROM best_times bt
		JOIN users u ON u.id = bt.user_id
		WHERE bt.map_id = $1 AND bt.laps = $2 ORDER BY bt.time_ms ASC LIMIT $3`, mapID, laps, limit)
	if err != nil {
		return nil, apperrors.ErrInternal
	}
	defer rows.Close()

	entries := []map[string]interface{}{}
	position := 1
	for rows.Next() {
		var displayName, bikeID string
		var timeMs int
		var updatedAt interface{}
		if err := rows.Scan(&displayName, &timeMs, &bikeID, &updatedAt); err != nil {
			return nil, apperrors.ErrInternal
		}
		entries = append(entries, map[string]interface{}{
			"position": position, "display_name": displayName, "time_ms": timeMs, "bike_id": bikeID, "created_at": updatedAt,
		})
		position++
	}

	return map[string]interface{}{"map_id": mapID, "laps": laps, "entries": entries}, nil
}
