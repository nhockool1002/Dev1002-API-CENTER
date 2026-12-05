// Package motobrawl (tasksengine.go) — tính kỳ (period) của nhiệm vụ và cập nhật tiến độ
// user_tasks từ snapshot thống kê (statsengine.go), dùng chung bởi SUBMIT_RESULT và REPORT_STATS.
// "map_wins" là metric duy nhất KHÔNG có trong user_stats — đếm trực tiếp từ races (số lần rank=1
// trên đúng map_id của nhiệm vụ) thay vì thêm cột đếm riêng.
package motobrawl

import (
	"fmt"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/jackc/pgx/v5"

	apperrors "dev1002-api-center/core-api/internal/errors"
)

// periodForTaskType trả "kỳ" hiện tại của 1 loại nhiệm vụ: ngày Việt Nam (daily), tuần ISO bắt
// đầu thứ Hai (weekly, time.Time.ISOWeek đã đúng chuẩn ISO-8601), hoặc "all" (achievement) —
// mục 5 phụ lục: "nhiệm vụ ngày theo ngày Việt Nam (UTC+7), nhiệm vụ tuần từ thứ Hai".
func periodForTaskType(taskType string, now time.Time) string {
	switch taskType {
	case "daily":
		return now.Format("2006-01-02")
	case "weekly":
		year, week := now.ISOWeek()
		return fmt.Sprintf("%d-W%02d", year, week)
	default:
		return "all"
	}
}

func updateTaskProgress(c *fiber.Ctx, tx pgx.Tx, userID string, snapshot statSnapshot) ([]string, *apperrors.AppError) {
	rows, err := tx.Query(c.Context(), `SELECT task_code, type, metric, target, map_id FROM tasks WHERE active = true`)
	if err != nil {
		return nil, apperrors.ErrInternal
	}
	type taskRow struct {
		code, taskType, metric string
		target                 int
		mapID                  *string
	}
	var tasksList []taskRow
	for rows.Next() {
		var t taskRow
		if err := rows.Scan(&t.code, &t.taskType, &t.metric, &t.target, &t.mapID); err != nil {
			rows.Close()
			return nil, apperrors.ErrInternal
		}
		tasksList = append(tasksList, t)
	}
	rows.Close()

	now := todayVN()
	changed := []string{}
	for _, t := range tasksList {
		var value int
		if t.metric == "map_wins" {
			if t.mapID == nil {
				continue
			}
			if err := tx.QueryRow(c.Context(), `SELECT COUNT(*) FROM races WHERE user_id = $1 AND map_id = $2 AND rank = 1`, userID, *t.mapID).Scan(&value); err != nil {
				return nil, apperrors.ErrInternal
			}
		} else {
			v, ok := snapshot.metricValue(t.metric)
			if !ok {
				continue
			}
			value = v
		}
		if value > t.target {
			value = t.target
		}

		period := periodForTaskType(t.taskType, now)
		var existing int
		err := tx.QueryRow(c.Context(), `SELECT progress FROM user_tasks WHERE user_id = $1 AND task_code = $2 AND period = $3`, userID, t.code, period).Scan(&existing)
		if err != nil && err != pgx.ErrNoRows {
			return nil, apperrors.ErrInternal
		}
		if err == nil && value <= existing {
			continue
		}

		if _, err := tx.Exec(c.Context(), `
			INSERT INTO user_tasks (user_id, task_code, period, progress, updated_at) VALUES ($1,$2,$3,$4,NOW())
			ON CONFLICT (user_id, task_code, period) DO UPDATE SET progress = $4, updated_at = NOW()`,
			userID, t.code, period, value); err != nil {
			return nil, apperrors.ErrInternal
		}
		changed = append(changed, t.code)
	}

	return changed, nil
}
