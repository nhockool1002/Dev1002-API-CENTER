// Package motobrawl (tournaments.go) — Nhóm Giải đấu: GET_TOURNAMENTS, GET_TOURNAMENT,
// JOIN_TOURNAMENT, SUBMIT_TOURNAMENT_RESULT, CLAIM_TOURNAMENT_REWARD (37-41 trong
// motobrawl_api_orders_batch2.md). Điểm mỗi chặng theo hạng: 1=15,2=12,3=10,4=8,5=6,6=5,7=4,8=3,
// 9=2, 10+ =1 (mục 6 #38). Kết quả chặng cũng ghi 1 dòng vào races (kỷ lục map + thống kê +
// nhiệm vụ) nhưng KHÔNG cộng xu thưởng đua thường (mục 6 #40) — điểm/thưởng giải đấu tách biệt.
package motobrawl

import (
	"encoding/json"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/jackc/pgx/v5"

	apperrors "dev1002-api-center/core-api/internal/errors"
	"dev1002-api-center/core-api/internal/workspaces"
)

var (
	errTournamentNotFound       = apperrors.New(404, "MOTO_TOURNAMENT_NOT_FOUND", "Không tìm thấy giải đấu.")
	errTournamentInsufficient   = apperrors.New(402, "MOTO_TOURNAMENT_INSUFFICIENT_COINS", "Không đủ xu.")
	errTournamentAlreadyJoined  = apperrors.New(409, "MOTO_TOURNAMENT_ALREADY_JOINED", "Bạn đã tham gia giải này rồi.")
	errTournamentNotOpen        = apperrors.New(409, "MOTO_TOURNAMENT_NOT_OPEN", "Giải đấu hiện không nhận đăng ký.")
	errTournamentNotJoined      = apperrors.New(409, "MOTO_TOURNAMENT_NOT_JOINED", "Bạn chưa tham gia giải này.")
	errTournamentStageDone      = apperrors.New(409, "MOTO_TOURNAMENT_STAGE_DONE", "Chặng này đã có kết quả.")
	errTournamentEnded          = apperrors.New(409, "MOTO_TOURNAMENT_ENDED", "Giải đấu đã kết thúc.")
	errTournamentResultInvalid  = apperrors.New(422, "MOTO_TOURNAMENT_RESULT_INVALID", "Kết quả không hợp lệ.")
	errTournamentNotFinished    = apperrors.New(409, "MOTO_TOURNAMENT_NOT_FINISHED", "Giải đấu chưa kết thúc.")
	errTournamentAlreadyClaimed = apperrors.New(409, "MOTO_TOURNAMENT_ALREADY_CLAIMED", "Bạn đã nhận thưởng này rồi.")
	errTournamentNoReward       = apperrors.New(404, "MOTO_TOURNAMENT_NO_REWARD", "Bạn không có phần thưởng ở giải này.")
)

func init() {
	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "GET_TOURNAMENTS", HTTPMethod: "GET", RoutePath: "/tournaments",
		Description: "Danh sách giải đấu đang mở, sắp mở và vừa kết thúc.",
		AuthLevel:   "APP_SIGN",
		RequestSchema: []workspaces.ParamSpec{
			{Name: "status", In: "query", Type: "string", Enum: []string{"upcoming", "active", "finished"}},
		},
		SuccessSample: map[string]interface{}{"tournaments": []interface{}{map[string]interface{}{
			"tournament_id": "t_2026w49", "name": "Cúp Sài Gòn tuần 49", "status": "active",
			"starts_at": "2026-12-01T00:00:00Z", "ends_at": "2026-12-07T16:59:59Z", "entry_fee": 500,
			"stages":  []interface{}{map[string]interface{}{"stage": 1, "map_id": "hem", "laps": 6}},
			"players": 128,
			"rewards": []interface{}{map[string]interface{}{"rank_from": 1, "rank_to": 1, "coins": 20000, "items": []interface{}{}}},
		}}},
		Changelog: []workspaces.ChangelogEntry{{Version: "1.0.0", Date: "2026-12-05", Note: "Khởi tạo danh sách giải đấu."}},
		Handler:   handleGetTournaments,
	})

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "GET_TOURNAMENT", HTTPMethod: "GET", RoutePath: "/tournaments/detail",
		Description: "Chi tiết một giải đấu kèm bảng điểm; nếu có token người chơi thì trả thêm tình trạng của chính người đó.",
		AuthLevel:   "APP_SIGN",
		RequestSchema: []workspaces.ParamSpec{
			{Name: "tournament_id", In: "query", Type: "string", Required: true},
			{Name: "limit", In: "query", Type: "number"},
		},
		SuccessSample: map[string]interface{}{
			"tournament_id": "t_2026w49", "name": "Cúp Sài Gòn tuần 49", "status": "active",
			"standings": []interface{}{map[string]interface{}{"rank": 1, "display_name": "Kang", "points": 25, "total_time_ms": 482000}},
			"me":        map[string]interface{}{"joined": true, "rank": 12, "points": 18, "stages_done": []interface{}{1}, "reward_claimed": false},
		},
		BusinessErrors: []workspaces.BusinessError{
			{Code: "MOTO_TOURNAMENT_NOT_FOUND", HTTPStatus: 404, Message: "Không tìm thấy giải đấu."},
		},
		Changelog: []workspaces.ChangelogEntry{{Version: "1.0.0", Date: "2026-12-05", Note: "Khởi tạo chi tiết giải đấu."}},
		Handler:   handleGetTournament,
	})

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "JOIN_TOURNAMENT", HTTPMethod: "POST", RoutePath: "/tournaments/join",
		Description: "Đăng ký tham gia một giải đang mở; trừ phí vào giải (nếu có).",
		AuthLevel:   "APP_SIGN_USER_JWT", RequireUserJWT: true,
		RequestSchema: []workspaces.ParamSpec{
			{Name: "tournament_id", In: "body", Type: "string", Required: true},
		},
		SuccessSample: map[string]interface{}{"joined": true, "coins": 12000, "entry_fee": 500},
		BusinessErrors: []workspaces.BusinessError{
			{Code: "MOTO_TOURNAMENT_INSUFFICIENT_COINS", HTTPStatus: 402, Message: "Không đủ xu."},
			{Code: "MOTO_TOURNAMENT_ALREADY_JOINED", HTTPStatus: 409, Message: "Bạn đã tham gia giải này rồi."},
			{Code: "MOTO_TOURNAMENT_NOT_OPEN", HTTPStatus: 409, Message: "Giải đấu hiện không nhận đăng ký."},
		},
		Changelog: []workspaces.ChangelogEntry{{Version: "1.0.0", Date: "2026-12-05", Note: "Khởi tạo đăng ký giải đấu."}},
		Handler:   handleJoinTournament,
	})

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "SUBMIT_TOURNAMENT_RESULT", HTTPMethod: "POST", RoutePath: "/tournaments/result",
		Description: "Gửi kết quả một chặng của giải đấu, tính điểm chặng và cập nhật bảng điểm.",
		AuthLevel:   "APP_SIGN_USER_JWT", RequireUserJWT: true,
		RequestSchema: []workspaces.ParamSpec{
			{Name: "tournament_id", In: "body", Type: "string", Required: true},
			{Name: "stage", In: "body", Type: "number", Required: true},
			{Name: "rank", In: "body", Type: "number", Required: true},
			{Name: "racers", In: "body", Type: "number", Required: true},
			{Name: "time_ms", In: "body", Type: "number", Required: true},
			{Name: "kos", In: "body", Type: "number", Required: true},
			{Name: "bike_id", In: "body", Type: "string", Required: true},
			{Name: "build", In: "body", Type: "string", Required: true, MaxLength: 20},
		},
		SuccessSample: map[string]interface{}{"stage": 1, "stage_points": 15, "points": 15, "rank": 4, "stages_left": 1},
		BusinessErrors: []workspaces.BusinessError{
			{Code: "MOTO_TOURNAMENT_NOT_JOINED", HTTPStatus: 409, Message: "Bạn chưa tham gia giải này."},
			{Code: "MOTO_TOURNAMENT_STAGE_DONE", HTTPStatus: 409, Message: "Chặng này đã có kết quả."},
			{Code: "MOTO_TOURNAMENT_ENDED", HTTPStatus: 409, Message: "Giải đấu đã kết thúc."},
			{Code: "MOTO_TOURNAMENT_RESULT_INVALID", HTTPStatus: 422, Message: "Kết quả không hợp lệ."},
		},
		Changelog: []workspaces.ChangelogEntry{{Version: "1.0.0", Date: "2026-12-05", Note: "Khởi tạo gửi kết quả chặng giải đấu."}},
		Handler:   handleSubmitTournamentResult,
	})

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "CLAIM_TOURNAMENT_REWARD", HTTPMethod: "POST", RoutePath: "/tournaments/claim",
		Description: "Nhận phần thưởng theo hạng chung cuộc sau khi giải đã kết thúc.",
		AuthLevel:   "APP_SIGN_USER_JWT", RequireUserJWT: true,
		RequestSchema: []workspaces.ParamSpec{
			{Name: "tournament_id", In: "body", Type: "string", Required: true},
		},
		SuccessSample: map[string]interface{}{"rank": 4, "coins": 17000, "granted": map[string]interface{}{"coins": 5000, "items": []interface{}{}}},
		BusinessErrors: []workspaces.BusinessError{
			{Code: "MOTO_TOURNAMENT_NOT_FINISHED", HTTPStatus: 409, Message: "Giải đấu chưa kết thúc."},
			{Code: "MOTO_TOURNAMENT_ALREADY_CLAIMED", HTTPStatus: 409, Message: "Bạn đã nhận thưởng này rồi."},
			{Code: "MOTO_TOURNAMENT_NO_REWARD", HTTPStatus: 404, Message: "Bạn không có phần thưởng ở giải này."},
		},
		Changelog: []workspaces.ChangelogEntry{{Version: "1.0.0", Date: "2026-12-05", Note: "Khởi tạo nhận thưởng giải đấu."}},
		Handler:   handleClaimTournamentReward,
	})
}

// pointsForTournamentRank: 1=15,2=12,3=10,4=8,5=6,6=5,7=4,8=3,9=2, 10+ =1 (mục 6 #38).
func pointsForTournamentRank(rank int) int {
	switch {
	case rank == 1:
		return 15
	case rank == 2:
		return 12
	case rank == 3:
		return 10
	case rank == 4:
		return 8
	case rank == 5:
		return 6
	case rank == 6:
		return 5
	case rank == 7:
		return 4
	case rank == 8:
		return 3
	case rank == 9:
		return 2
	default:
		return 1
	}
}

func tournamentStatus(now, startsAt, endsAt time.Time) string {
	if now.Before(startsAt) {
		return "upcoming"
	}
	if now.After(endsAt) {
		return "finished"
	}
	return "active"
}

type tournamentStageDef struct {
	Stage int    `json:"stage"`
	MapID string `json:"map_id"`
	Laps  int    `json:"laps"`
}

func handleGetTournaments(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	status := c.Query("status", "active")
	now := time.Now().UTC()

	rows, err := tx.Query(c.Context(), `
		SELECT t.tournament_id, t.name, t.starts_at, t.ends_at, t.entry_fee, t.stages, t.rewards,
			(SELECT COUNT(*) FROM tournament_entries e WHERE e.tournament_id = t.tournament_id) AS players
		FROM tournaments t
		WHERE t.active = true ORDER BY t.starts_at ASC`)
	if err != nil {
		return nil, apperrors.ErrInternal
	}
	defer rows.Close()

	tournaments := []map[string]interface{}{}
	for rows.Next() {
		var id, name string
		var startsAt, endsAt time.Time
		var entryFee, players int
		var stagesRaw, rewardsRaw []byte
		if err := rows.Scan(&id, &name, &startsAt, &endsAt, &entryFee, &stagesRaw, &rewardsRaw, &players); err != nil {
			return nil, apperrors.ErrInternal
		}
		st := tournamentStatus(now, startsAt, endsAt)
		if st != status {
			continue
		}
		var stages []interface{}
		var rewards []interface{}
		_ = json.Unmarshal(stagesRaw, &stages)
		_ = json.Unmarshal(rewardsRaw, &rewards)
		tournaments = append(tournaments, map[string]interface{}{
			"tournament_id": id, "name": name, "status": st, "starts_at": startsAt, "ends_at": endsAt,
			"entry_fee": entryFee, "stages": stages, "players": players, "rewards": rewards,
		})
	}

	return map[string]interface{}{"tournaments": tournaments}, nil
}

func loadTournament(c *fiber.Ctx, tx pgx.Tx, tournamentID string) (startsAt, endsAt time.Time, entryFee int, allowRetry bool, name string, stagesRaw, rewardsRaw []byte, aerr *apperrors.AppError) {
	row := tx.QueryRow(c.Context(), `SELECT name, starts_at, ends_at, entry_fee, allow_retry, stages, rewards FROM tournaments WHERE tournament_id = $1 AND active = true`, tournamentID)
	if err := row.Scan(&name, &startsAt, &endsAt, &entryFee, &allowRetry, &stagesRaw, &rewardsRaw); err != nil {
		if err == pgx.ErrNoRows {
			return time.Time{}, time.Time{}, 0, false, "", nil, nil, errTournamentNotFound
		}
		return time.Time{}, time.Time{}, 0, false, "", nil, nil, apperrors.ErrInternal
	}
	return startsAt, endsAt, entryFee, allowRetry, name, stagesRaw, rewardsRaw, nil
}

func handleGetTournament(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	tournamentID := c.Query("tournament_id")
	limit := minInt(maxInt(intQueryDefault(c, "limit", 20), 1), 100)

	startsAt, endsAt, _, _, name, _, _, aerr := loadTournament(c, tx, tournamentID)
	if aerr != nil {
		return nil, aerr
	}
	now := time.Now().UTC()
	status := tournamentStatus(now, startsAt, endsAt)

	rows, err := tx.Query(c.Context(), `
		SELECT u.display_name, e.points, e.total_time_ms FROM tournament_entries e
		JOIN users u ON u.id = e.user_id
		WHERE e.tournament_id = $1 ORDER BY e.points DESC, e.total_time_ms ASC LIMIT $2`, tournamentID, limit)
	if err != nil {
		return nil, apperrors.ErrInternal
	}
	standings := []map[string]interface{}{}
	rank := 0
	for rows.Next() {
		var displayName string
		var points int
		var totalTimeMs int64
		if err := rows.Scan(&displayName, &points, &totalTimeMs); err != nil {
			rows.Close()
			return nil, apperrors.ErrInternal
		}
		rank++
		standings = append(standings, map[string]interface{}{"rank": rank, "display_name": displayName, "points": points, "total_time_ms": totalTimeMs})
	}
	rows.Close()

	var me interface{}
	if userID := currentUserID(c); userID != "" {
		var points int
		var totalTimeMs int64
		var rewardClaimed bool
		err := tx.QueryRow(c.Context(), `SELECT points, total_time_ms, reward_claimed FROM tournament_entries WHERE tournament_id = $1 AND user_id = $2`, tournamentID, userID).Scan(&points, &totalTimeMs, &rewardClaimed)
		if err == nil {
			var myRank int
			if err := tx.QueryRow(c.Context(), `
				SELECT rnk FROM (SELECT user_id, RANK() OVER (ORDER BY points DESC, total_time_ms ASC) rnk FROM tournament_entries WHERE tournament_id = $1) t
				WHERE user_id = $2`, tournamentID, userID).Scan(&myRank); err != nil {
				return nil, apperrors.ErrInternal
			}
			stageRows, err := tx.Query(c.Context(), `SELECT stage FROM tournament_results WHERE tournament_id = $1 AND user_id = $2 ORDER BY stage ASC`, tournamentID, userID)
			if err != nil {
				return nil, apperrors.ErrInternal
			}
			stagesDone := []int{}
			for stageRows.Next() {
				var s int
				if err := stageRows.Scan(&s); err != nil {
					stageRows.Close()
					return nil, apperrors.ErrInternal
				}
				stagesDone = append(stagesDone, s)
			}
			stageRows.Close()
			me = map[string]interface{}{"joined": true, "rank": myRank, "points": points, "stages_done": stagesDone, "reward_claimed": rewardClaimed}
		} else if err != pgx.ErrNoRows {
			return nil, apperrors.ErrInternal
		}
	}

	return map[string]interface{}{"tournament_id": tournamentID, "name": name, "status": status, "standings": standings, "me": me}, nil
}

func handleJoinTournament(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	userID := currentUserID(c)
	tournamentID := stringField(body, "tournament_id")
	idemKey := c.Get("Idempotency-Key")

	if idemKey != "" {
		if replayed, err := findIdempotentCoinTx(c, tx, userID, idemKey, "tournament"); err == nil && replayed {
			var coins int64
			if err := tx.QueryRow(c.Context(), `SELECT coins FROM wallets WHERE user_id = $1`, userID).Scan(&coins); err == nil {
				var entryFee int
				_, _, entryFee, _, _, _, _, _ = loadTournament(c, tx, tournamentID)
				return map[string]interface{}{"joined": true, "coins": coins, "entry_fee": entryFee}, nil
			}
		}
	}

	startsAt, endsAt, entryFee, _, _, _, _, aerr := loadTournament(c, tx, tournamentID)
	if aerr != nil {
		return nil, aerr
	}
	now := time.Now().UTC()
	if tournamentStatus(now, startsAt, endsAt) != "active" {
		return nil, errTournamentNotOpen
	}

	var exists bool
	if err := tx.QueryRow(c.Context(), `SELECT EXISTS(SELECT 1 FROM tournament_entries WHERE tournament_id = $1 AND user_id = $2)`, tournamentID, userID).Scan(&exists); err != nil {
		return nil, apperrors.ErrInternal
	}
	if exists {
		return nil, errTournamentAlreadyJoined
	}

	var coins int64
	if entryFee > 0 {
		var err error
		row := tx.QueryRow(c.Context(), `UPDATE wallets SET coins = coins - $1, updated_at = NOW() WHERE user_id = $2 AND coins >= $1 RETURNING coins`, entryFee, userID)
		if err = row.Scan(&coins); err != nil {
			if err == pgx.ErrNoRows {
				return nil, errTournamentInsufficient
			}
			return nil, apperrors.ErrInternal
		}
		if _, err := tx.Exec(c.Context(), `
			INSERT INTO coin_transactions (user_id, delta, balance_after, reason, ref, idempotency_key) VALUES ($1,$2,$3,'tournament',$4,$5)`,
			userID, -int64(entryFee), coins, tournamentID, nullableString(idemKey)); err != nil {
			return nil, apperrors.ErrInternal
		}
	} else {
		if err := tx.QueryRow(c.Context(), `SELECT coins FROM wallets WHERE user_id = $1`, userID).Scan(&coins); err != nil {
			return nil, apperrors.ErrInternal
		}
	}

	if _, err := tx.Exec(c.Context(), `INSERT INTO tournament_entries (tournament_id, user_id) VALUES ($1,$2)`, tournamentID, userID); err != nil {
		return nil, apperrors.ErrInternal
	}

	return map[string]interface{}{"joined": true, "coins": coins, "entry_fee": entryFee}, nil
}

func handleSubmitTournamentResult(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	userID := currentUserID(c)
	tournamentID := stringField(body, "tournament_id")
	stage := intFieldDefault(body, "stage", 0)
	rank := intFieldDefault(body, "rank", 0)
	racers := intFieldDefault(body, "racers", 0)
	timeMs := intFieldDefault(body, "time_ms", 0)
	kos := intFieldDefault(body, "kos", 0)
	bikeID := stringField(body, "bike_id")
	build := stringField(body, "build")

	if racers < 2 || racers > 20 || rank < 1 || rank > racers || timeMs <= 0 || kos < 0 || kos > 200 || bikeID == "" || build == "" {
		return nil, errTournamentResultInvalid
	}

	_, endsAt, _, allowRetry, _, stagesRaw, _, aerr := loadTournament(c, tx, tournamentID)
	if aerr != nil {
		return nil, aerr
	}
	if time.Now().UTC().After(endsAt) {
		return nil, errTournamentEnded
	}
	var stages []tournamentStageDef
	_ = json.Unmarshal(stagesRaw, &stages)
	var stageDef *tournamentStageDef
	for i := range stages {
		if stages[i].Stage == stage {
			stageDef = &stages[i]
			break
		}
	}
	if stageDef == nil {
		return nil, errTournamentResultInvalid
	}

	var joined bool
	if err := tx.QueryRow(c.Context(), `SELECT EXISTS(SELECT 1 FROM tournament_entries WHERE tournament_id = $1 AND user_id = $2)`, tournamentID, userID).Scan(&joined); err != nil {
		return nil, apperrors.ErrInternal
	}
	if !joined {
		return nil, errTournamentNotJoined
	}

	var existingTimeMs, existingPoints int
	err := tx.QueryRow(c.Context(), `SELECT time_ms, points FROM tournament_results WHERE tournament_id = $1 AND user_id = $2 AND stage = $3`, tournamentID, userID, stage).Scan(&existingTimeMs, &existingPoints)
	hasExisting := err == nil
	if !hasExisting && err != pgx.ErrNoRows {
		return nil, apperrors.ErrInternal
	}
	if hasExisting {
		if !allowRetry {
			return nil, errTournamentStageDone
		}
		if timeMs >= existingTimeMs {
			// Không tốt hơn lần trước: giữ nguyên kết quả cũ, trả lại tình trạng hiện tại (coi như
			// gọi lặp) thay vì ghi đè bằng kết quả kém hơn.
			var totalPoints, stagesDone int
			var totalTimeMs int64
			if err := tx.QueryRow(c.Context(), `SELECT COALESCE(SUM(points),0), COALESCE(SUM(time_ms),0), COUNT(*) FROM tournament_results WHERE tournament_id = $1 AND user_id = $2`, tournamentID, userID).Scan(&totalPoints, &totalTimeMs, &stagesDone); err != nil {
				return nil, apperrors.ErrInternal
			}
			stagesLeft := maxInt(0, len(stages)-stagesDone)
			return map[string]interface{}{"stage": stage, "stage_points": existingPoints, "points": totalPoints, "rank": rank, "stages_left": stagesLeft}, nil
		}
	}

	stagePoints := pointsForTournamentRank(rank)

	var raceID string
	if err := tx.QueryRow(c.Context(), `
		INSERT INTO races (user_id, map_id, laps, racers, rank, time_ms, kos, missions_done, bike_id, build, coins_earned, tournament_id, stage)
		VALUES ($1,$2,$3,$4,$5,$6,$7,'[]',$8,$9,0,$10,$11) RETURNING id`,
		userID, stageDef.MapID, stageDef.Laps, racers, rank, timeMs, kos, bikeID, build, tournamentID, stage).Scan(&raceID); err != nil {
		return nil, apperrors.ErrInternal
	}

	if _, aerr := applyMapProgress(c, tx, userID, stageDef.MapID, rank, timeMs); aerr != nil {
		return nil, aerr
	}
	snapshot, aerr := applyUserStatsFromRace(c, tx, userID, rank, kos)
	if aerr != nil {
		return nil, aerr
	}
	if _, aerr := updateTaskProgress(c, tx, userID, snapshot); aerr != nil {
		return nil, aerr
	}

	if _, err := tx.Exec(c.Context(), `
		INSERT INTO tournament_results (tournament_id, user_id, stage, rank, time_ms, points, race_id) VALUES ($1,$2,$3,$4,$5,$6,$7)
		ON CONFLICT (tournament_id, user_id, stage) DO UPDATE SET rank = $4, time_ms = $5, points = $6, race_id = $7, created_at = NOW()`,
		tournamentID, userID, stage, rank, timeMs, stagePoints, raceID); err != nil {
		return nil, apperrors.ErrInternal
	}

	var totalPoints int
	var totalTimeMs int64
	var stagesDone int
	if err := tx.QueryRow(c.Context(), `
		SELECT COALESCE(SUM(points),0), COALESCE(SUM(time_ms),0), COUNT(*) FROM tournament_results WHERE tournament_id = $1 AND user_id = $2`,
		tournamentID, userID).Scan(&totalPoints, &totalTimeMs, &stagesDone); err != nil {
		return nil, apperrors.ErrInternal
	}
	if _, err := tx.Exec(c.Context(), `UPDATE tournament_entries SET points = $1, total_time_ms = $2, stages_done = $3 WHERE tournament_id = $4 AND user_id = $5`,
		totalPoints, totalTimeMs, stagesDone, tournamentID, userID); err != nil {
		return nil, apperrors.ErrInternal
	}

	stagesLeft := len(stages) - stagesDone
	if stagesLeft < 0 {
		stagesLeft = 0
	}
	return map[string]interface{}{"stage": stage, "stage_points": stagePoints, "points": totalPoints, "rank": rank, "stages_left": stagesLeft}, nil
}

type tournamentRewardTier struct {
	RankFrom int           `json:"rank_from"`
	RankTo   int           `json:"rank_to"`
	Coins    int64         `json:"coins"`
	Items    []interface{} `json:"items"`
}

func handleClaimTournamentReward(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	userID := currentUserID(c)
	tournamentID := stringField(body, "tournament_id")

	_, endsAt, _, _, _, _, rewardsRaw, aerr := loadTournament(c, tx, tournamentID)
	if aerr != nil {
		return nil, aerr
	}
	if time.Now().UTC().Before(endsAt) {
		return nil, errTournamentNotFinished
	}

	var points int
	var totalTimeMs int64
	var rewardClaimed bool
	err := tx.QueryRow(c.Context(), `SELECT points, total_time_ms, reward_claimed FROM tournament_entries WHERE tournament_id = $1 AND user_id = $2`, tournamentID, userID).Scan(&points, &totalTimeMs, &rewardClaimed)
	if err != nil {
		if err == pgx.ErrNoRows {
			return nil, errTournamentNoReward
		}
		return nil, apperrors.ErrInternal
	}
	if rewardClaimed {
		return nil, errTournamentAlreadyClaimed
	}

	var rank int
	if err := tx.QueryRow(c.Context(), `
		SELECT rnk FROM (SELECT user_id, RANK() OVER (ORDER BY points DESC, total_time_ms ASC) rnk FROM tournament_entries WHERE tournament_id = $1) t
		WHERE user_id = $2`, tournamentID, userID).Scan(&rank); err != nil {
		return nil, apperrors.ErrInternal
	}

	var tiers []tournamentRewardTier
	_ = json.Unmarshal(rewardsRaw, &tiers)
	var tier *tournamentRewardTier
	for i := range tiers {
		if rank >= tiers[i].RankFrom && rank <= tiers[i].RankTo {
			tier = &tiers[i]
			break
		}
	}
	if tier == nil {
		return nil, errTournamentNoReward
	}

	tag, err := tx.Exec(c.Context(), `UPDATE tournament_entries SET reward_claimed = true, final_rank = $1 WHERE tournament_id = $2 AND user_id = $3 AND reward_claimed = false`, rank, tournamentID, userID)
	if err != nil {
		return nil, apperrors.ErrInternal
	}
	if tag.RowsAffected() == 0 {
		return nil, errTournamentAlreadyClaimed
	}

	items := parseRewardItems(tier.Items)
	newCoins, grantedCoins, resultItems, aerr := grantReward(c, tx, userID, "tournament", "tournament", tier.Coins, items)
	if aerr != nil {
		return nil, aerr
	}
	return map[string]interface{}{
		"rank": rank, "coins": newCoins,
		"granted": map[string]interface{}{"coins": grantedCoins, "items": resultItems},
	}, nil
}

func intQueryDefault(c *fiber.Ctx, key string, def int) int {
	v := c.Query(key)
	if v == "" {
		return def
	}
	n := 0
	for _, ch := range v {
		if ch < '0' || ch > '9' {
			return def
		}
		n = n*10 + int(ch-'0')
	}
	return n
}
