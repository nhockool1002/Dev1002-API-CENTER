// Package motobrawl (statsengine.go) — cập nhật user_stats (bảng thống kê cộng dồn), dùng
// chung bởi SUBMIT_RESULT (races.go) và REPORT_STATS (stats.go). Giá trị trả về là snapshot sau
// khi cộng dồn — dùng trực tiếp để so khớp metric của updateTaskProgress (tasksengine.go).
package motobrawl

import (
	"github.com/gofiber/fiber/v2"
	"github.com/jackc/pgx/v5"

	apperrors "dev1002-api-center/core-api/internal/errors"
)

type statSnapshot struct {
	races, wins, top3, kos, wheelieS, policeEscapes int
	distanceM                                       int64
}

func (s statSnapshot) metricValue(metric string) (int, bool) {
	switch metric {
	case "races":
		return s.races, true
	case "wins":
		return s.wins, true
	case "top3":
		return s.top3, true
	case "kos":
		return s.kos, true
	case "wheelie_s":
		return s.wheelieS, true
	case "police_escapes":
		return s.policeEscapes, true
	case "distance_km":
		return int(s.distanceM / 1000), true
	default:
		return 0, false
	}
}

func ensureUserStatsRow(c *fiber.Ctx, tx pgx.Tx, userID string) *apperrors.AppError {
	if _, err := tx.Exec(c.Context(), `INSERT INTO user_stats (user_id) VALUES ($1) ON CONFLICT (user_id) DO NOTHING`, userID); err != nil {
		return apperrors.ErrInternal
	}
	return nil
}

func loadStatSnapshot(c *fiber.Ctx, tx pgx.Tx, userID string) (statSnapshot, *apperrors.AppError) {
	var s statSnapshot
	row := tx.QueryRow(c.Context(), `
		SELECT races, wins, top3, kos, wheelie_s, police_escapes, distance_m FROM user_stats WHERE user_id = $1`, userID)
	if err := row.Scan(&s.races, &s.wins, &s.top3, &s.kos, &s.wheelieS, &s.policeEscapes, &s.distanceM); err != nil {
		return s, apperrors.ErrInternal
	}
	return s, nil
}

// applyUserStatsFromRace cộng dồn thống kê từ 1 lần SUBMIT_RESULT về đích.
func applyUserStatsFromRace(c *fiber.Ctx, tx pgx.Tx, userID string, rank, kos int) (statSnapshot, *apperrors.AppError) {
	if aerr := ensureUserStatsRow(c, tx, userID); aerr != nil {
		return statSnapshot{}, aerr
	}
	win, top3 := 0, 0
	if rank == 1 {
		win = 1
	}
	if rank <= 3 {
		top3 = 1
	}
	if _, err := tx.Exec(c.Context(), `
		UPDATE user_stats SET races = races + 1, wins = wins + $1, top3 = top3 + $2, kos = kos + $3, updated_at = NOW()
		WHERE user_id = $4`, win, top3, kos, userID); err != nil {
		return statSnapshot{}, apperrors.ErrInternal
	}
	return loadStatSnapshot(c, tx, userID)
}

// applyUserStatsFromReport cộng dồn thống kê từ REPORT_STATS (các chỉ số SUBMIT_RESULT không có).
func applyUserStatsFromReport(c *fiber.Ctx, tx pgx.Tx, userID string, distanceM int64, wheelieS, kos, policeEscapes, crashes, nitroUses int) (statSnapshot, *apperrors.AppError) {
	if aerr := ensureUserStatsRow(c, tx, userID); aerr != nil {
		return statSnapshot{}, aerr
	}
	if _, err := tx.Exec(c.Context(), `
		UPDATE user_stats SET
			distance_m = distance_m + $1, wheelie_s = wheelie_s + $2, kos = kos + $3,
			police_escapes = police_escapes + $4, crashes = crashes + $5, nitro_uses = nitro_uses + $6, updated_at = NOW()
		WHERE user_id = $7`, distanceM, wheelieS, kos, policeEscapes, crashes, nitroUses, userID); err != nil {
		return statSnapshot{}, apperrors.ErrInternal
	}
	return loadStatSnapshot(c, tx, userID)
}
