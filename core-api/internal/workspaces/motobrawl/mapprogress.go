// Package motobrawl (mapprogress.go) — GET_MAP_PROGRESS (31 trong motobrawl_api_orders_batch2.md)
// + applyMapProgress, hàm dùng chung cập nhật map_progress từ SUBMIT_RESULT (races.go) và
// SUBMIT_TOURNAMENT_RESULT (tournaments.go) — mỗi cuộc đua về đích đều tính là 1 lần chạy map đó
// (mục 6 Order Format #40: "Kết quả chặng cũng được ghi như một cuộc đua thường").
package motobrawl

import (
	"github.com/gofiber/fiber/v2"
	"github.com/jackc/pgx/v5"

	apperrors "dev1002-api-center/core-api/internal/errors"
	"dev1002-api-center/core-api/internal/workspaces"
)

func init() {
	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "GET_MAP_PROGRESS", HTTPMethod: "GET", RoutePath: "/maps",
		Description: "Danh sách map kèm tiến độ của người chơi: đã mở, hạng tốt nhất, thời gian tốt nhất, số sao.",
		AuthLevel:   "APP_SIGN_USER_JWT", RequireUserJWT: true,
		SuccessSample: map[string]interface{}{"maps": []interface{}{
			map[string]interface{}{"map_id": "hem", "name": "Hẻm Sài Gòn", "order": 1, "default_laps": 6, "always_open": false, "unlocked": true, "best_rank": 1, "best_time_ms": 241530, "stars": 3, "races": 4},
		}},
		Changelog: []workspaces.ChangelogEntry{{Version: "1.0.0", Date: "2026-12-05", Note: "Khởi tạo tiến độ map."}},
		Handler:   handleGetMapProgress,
	})
}

func handleGetMapProgress(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	userID := currentUserID(c)

	rows, err := tx.Query(c.Context(), `
		SELECT m.map_id, m.name, m.sort_order, m.default_laps, m.always_open,
		       COALESCE(mp.unlocked, false), mp.best_rank, mp.best_time_ms, COALESCE(mp.stars, 0), COALESCE(mp.races, 0)
		FROM maps m
		LEFT JOIN map_progress mp ON mp.map_id = m.map_id AND mp.user_id = $1
		WHERE m.active = true ORDER BY m.sort_order, m.map_id`, userID)
	if err != nil {
		return nil, apperrors.ErrInternal
	}
	defer rows.Close()

	maps := []map[string]interface{}{}
	rank := 0
	for rows.Next() {
		var mapID, name string
		var sortOrder, defaultLaps int
		var alwaysOpen, unlocked bool
		var bestRank, bestTimeMs *int
		var stars, races int
		if err := rows.Scan(&mapID, &name, &sortOrder, &defaultLaps, &alwaysOpen, &unlocked, &bestRank, &bestTimeMs, &stars, &races); err != nil {
			return nil, apperrors.ErrInternal
		}
		rank++
		// Hai map đầu (theo sort_order) luôn mở, cộng thêm map always_open (mục 6 Order Format #31).
		if alwaysOpen || rank <= 2 {
			unlocked = true
		}
		maps = append(maps, map[string]interface{}{
			"map_id": mapID, "name": name, "order": sortOrder, "default_laps": defaultLaps, "always_open": alwaysOpen,
			"unlocked": unlocked, "best_rank": intPtrToJSON(bestRank), "best_time_ms": intPtrToJSON(bestTimeMs),
			"stars": stars, "races": races,
		})
	}

	return map[string]interface{}{"maps": maps}, nil
}

func intPtrToJSON(v *int) interface{} {
	if v == nil {
		return nil
	}
	return *v
}

func starsForRank(rank int) int {
	switch {
	case rank == 1:
		return 3
	case rank <= 3:
		return 2
	default:
		return 1
	}
}

// applyMapProgress cập nhật map_progress sau 1 lần về đích (races+1, best_rank/best_time_ms nhỏ
// hơn, stars cao nhất đạt được) và tự mở map KẾ TIẾP (theo sort_order) nếu rank <= 3, trả về
// map_id vừa được mở lần đầu (hoặc "" nếu không có map nào vừa mở — map kế tiếp không tồn tại,
// đã mở sẵn, hoặc rank > 3).
func applyMapProgress(c *fiber.Ctx, tx pgx.Tx, userID, mapID string, rank, timeMs int) (string, *apperrors.AppError) {
	newStars := starsForRank(rank)
	if _, err := tx.Exec(c.Context(), `
		INSERT INTO map_progress (user_id, map_id, best_rank, best_time_ms, stars, races, unlocked, updated_at)
		VALUES ($1,$2,$3,$4,$5,1,true,NOW())
		ON CONFLICT (user_id, map_id) DO UPDATE SET
			best_rank = LEAST(COALESCE(map_progress.best_rank, $3), $3),
			best_time_ms = LEAST(COALESCE(map_progress.best_time_ms, $4), $4),
			stars = GREATEST(map_progress.stars, $5),
			races = map_progress.races + 1,
			unlocked = true,
			updated_at = NOW()`,
		userID, mapID, rank, timeMs, newStars); err != nil {
		return "", apperrors.ErrInternal
	}

	if rank > 3 {
		return "", nil
	}

	var nextMapID string
	err := tx.QueryRow(c.Context(), `
		SELECT map_id FROM maps WHERE active = true AND sort_order > (SELECT sort_order FROM maps WHERE map_id = $1)
		ORDER BY sort_order ASC LIMIT 1`, mapID).Scan(&nextMapID)
	if err != nil {
		if err == pgx.ErrNoRows {
			return "", nil
		}
		return "", apperrors.ErrInternal
	}

	var alreadyUnlocked bool
	if err := tx.QueryRow(c.Context(), `SELECT COALESCE(unlocked, false) FROM map_progress WHERE user_id = $1 AND map_id = $2`, userID, nextMapID).Scan(&alreadyUnlocked); err != nil && err != pgx.ErrNoRows {
		return "", apperrors.ErrInternal
	}
	if alreadyUnlocked {
		return "", nil
	}

	if _, err := tx.Exec(c.Context(), `
		INSERT INTO map_progress (user_id, map_id, unlocked, updated_at) VALUES ($1,$2,true,NOW())
		ON CONFLICT (user_id, map_id) DO UPDATE SET unlocked = true, updated_at = NOW()`,
		userID, nextMapID); err != nil {
		return "", apperrors.ErrInternal
	}
	return nextMapID, nil
}
