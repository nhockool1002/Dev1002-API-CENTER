// Package motobrawl (tasks.go) — Nhóm Nhiệm vụ: GET_TASKS, CLAIM_TASK (33-34 trong
// motobrawl_api_orders_batch2.md). Tiến độ (user_tasks.progress) được SUBMIT_RESULT/REPORT_STATS
// cập nhật tự động qua updateTaskProgress (tasksengine.go) — API này chỉ đọc và nhận thưởng.
package motobrawl

import (
	"encoding/json"

	"github.com/gofiber/fiber/v2"
	"github.com/jackc/pgx/v5"

	apperrors "dev1002-api-center/core-api/internal/errors"
	"dev1002-api-center/core-api/internal/workspaces"
)

var (
	errTaskNotFound       = apperrors.New(404, "MOTO_TASK_NOT_FOUND", "Không tìm thấy nhiệm vụ.")
	errTaskNotCompleted   = apperrors.New(409, "MOTO_TASK_NOT_COMPLETED", "Nhiệm vụ chưa hoàn thành.")
	errTaskAlreadyClaimed = apperrors.New(409, "MOTO_TASK_ALREADY_CLAIMED", "Bạn đã nhận thưởng nhiệm vụ này rồi.")
)

func init() {
	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "GET_TASKS", HTTPMethod: "GET", RoutePath: "/tasks",
		Description: "Danh sách nhiệm vụ ngày/tuần/thành tựu đang hoạt động kèm tiến độ hiện tại của người chơi trong kỳ hiện tại.",
		AuthLevel:   "APP_SIGN_USER_JWT", RequireUserJWT: true,
		SuccessSample: map[string]interface{}{
			"tasks": []interface{}{map[string]interface{}{
				"task_code": "daily_ko_5", "type": "daily", "title": "Hạ gục 5 đối thủ", "metric": "kos",
				"target": 5, "progress": 5, "claimed": false,
				"reward": map[string]interface{}{"coins": 200, "items": []interface{}{}},
			}},
		},
		Changelog: []workspaces.ChangelogEntry{{Version: "1.0.0", Date: "2026-12-05", Note: "Khởi tạo danh sách nhiệm vụ."}},
		Handler:   handleGetTasks,
	})

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "CLAIM_TASK", HTTPMethod: "POST", RoutePath: "/tasks/claim",
		Description: "Nhận thưởng của một nhiệm vụ đã hoàn thành (progress >= target) trong kỳ hiện tại.",
		AuthLevel:   "APP_SIGN_USER_JWT", RequireUserJWT: true,
		RequestSchema: []workspaces.ParamSpec{
			{Name: "task_code", In: "body", Type: "string", Required: true},
		},
		SuccessSample: map[string]interface{}{
			"task_code": "daily_ko_5", "coins": 13200, "items": []interface{}{},
		},
		BusinessErrors: []workspaces.BusinessError{
			{Code: "MOTO_TASK_NOT_FOUND", HTTPStatus: 404, Message: "Không tìm thấy nhiệm vụ."},
			{Code: "MOTO_TASK_NOT_COMPLETED", HTTPStatus: 409, Message: "Nhiệm vụ chưa hoàn thành."},
			{Code: "MOTO_TASK_ALREADY_CLAIMED", HTTPStatus: 409, Message: "Bạn đã nhận thưởng nhiệm vụ này rồi."},
		},
		Changelog: []workspaces.ChangelogEntry{{Version: "1.0.0", Date: "2026-12-05", Note: "Khởi tạo nhận thưởng nhiệm vụ."}},
		Handler:   handleClaimTask,
	})
}

type rewardSpec struct {
	Coins int64
	Items []rewardItemSpec
}

func parseRewardJSON(raw []byte) rewardSpec {
	var m map[string]interface{}
	_ = json.Unmarshal(raw, &m)
	coinsF, _ := m["coins"].(float64)
	return rewardSpec{Coins: int64(coinsF), Items: parseRewardItems(m["items"])}
}

func handleGetTasks(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	userID := currentUserID(c)
	now := todayVN()

	rows, err := tx.Query(c.Context(), `
		SELECT task_code, type, title, metric, target, reward FROM tasks
		WHERE active = true ORDER BY sort_order ASC, task_code ASC`)
	if err != nil {
		return nil, apperrors.ErrInternal
	}
	type taskRow struct {
		code, taskType, title, metric string
		target                        int
		rewardRaw                     []byte
	}
	var taskList []taskRow
	for rows.Next() {
		var t taskRow
		if err := rows.Scan(&t.code, &t.taskType, &t.title, &t.metric, &t.target, &t.rewardRaw); err != nil {
			rows.Close()
			return nil, apperrors.ErrInternal
		}
		taskList = append(taskList, t)
	}
	rows.Close()

	tasks := []map[string]interface{}{}
	for _, t := range taskList {
		period := periodForTaskType(t.taskType, now)
		var progress int
		var claimedAt interface{}
		err := tx.QueryRow(c.Context(), `SELECT progress, claimed_at FROM user_tasks WHERE user_id = $1 AND task_code = $2 AND period = $3`, userID, t.code, period).Scan(&progress, &claimedAt)
		if err != nil && err != pgx.ErrNoRows {
			return nil, apperrors.ErrInternal
		}
		reward := parseRewardJSON(t.rewardRaw)
		tasks = append(tasks, map[string]interface{}{
			"task_code": t.code, "type": t.taskType, "title": t.title, "metric": t.metric, "target": t.target,
			"progress": progress, "claimed": claimedAt != nil,
			"reward": map[string]interface{}{"coins": reward.Coins, "items": rewardItemsToJSON(reward.Items)},
		})
	}

	return map[string]interface{}{"tasks": tasks}, nil
}

func rewardItemsToJSON(items []rewardItemSpec) []map[string]interface{} {
	out := make([]map[string]interface{}, 0, len(items))
	for _, it := range items {
		out = append(out, map[string]interface{}{"item_code": it.ItemCode, "qty": it.Qty})
	}
	return out
}

func handleClaimTask(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	userID := currentUserID(c)
	taskCode := stringField(body, "task_code")

	var taskType string
	var target int
	var rewardRaw []byte
	row := tx.QueryRow(c.Context(), `SELECT type, target, reward FROM tasks WHERE task_code = $1 AND active = true`, taskCode)
	if err := row.Scan(&taskType, &target, &rewardRaw); err != nil {
		if err == pgx.ErrNoRows {
			return nil, errTaskNotFound
		}
		return nil, apperrors.ErrInternal
	}

	period := periodForTaskType(taskType, todayVN())
	var progress int
	var claimedAt interface{}
	err := tx.QueryRow(c.Context(), `SELECT progress, claimed_at FROM user_tasks WHERE user_id = $1 AND task_code = $2 AND period = $3`, userID, taskCode, period).Scan(&progress, &claimedAt)
	if err != nil && err != pgx.ErrNoRows {
		return nil, apperrors.ErrInternal
	}
	if claimedAt != nil {
		return nil, errTaskAlreadyClaimed
	}
	if progress < target {
		return nil, errTaskNotCompleted
	}

	tag, err := tx.Exec(c.Context(), `UPDATE user_tasks SET claimed_at = NOW() WHERE user_id = $1 AND task_code = $2 AND period = $3 AND claimed_at IS NULL`, userID, taskCode, period)
	if err != nil {
		return nil, apperrors.ErrInternal
	}
	if tag.RowsAffected() == 0 {
		return nil, errTaskAlreadyClaimed
	}

	reward := parseRewardJSON(rewardRaw)
	newCoins, _, resultItems, aerr := grantReward(c, tx, userID, "task", "task", reward.Coins, reward.Items)
	if aerr != nil {
		return nil, aerr
	}
	return map[string]interface{}{"task_code": taskCode, "coins": newCoins, "items": resultItems}, nil
}
