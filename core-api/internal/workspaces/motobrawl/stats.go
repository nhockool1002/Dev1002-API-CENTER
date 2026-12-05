// Package motobrawl (stats.go) — REPORT_STATS (32 trong motobrawl_api_orders_batch2.md): các
// chỉ số SUBMIT_RESULT chưa có, dùng để cộng dồn user_stats và tiến độ nhiệm vụ/thành tựu.
package motobrawl

import (
	"github.com/gofiber/fiber/v2"
	"github.com/jackc/pgx/v5"

	apperrors "dev1002-api-center/core-api/internal/errors"
	"dev1002-api-center/core-api/internal/workspaces"
)

var errInvalidStats = apperrors.New(422, "MOTO_STATS_INVALID", "Dữ liệu không hợp lệ.")

func init() {
	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "REPORT_STATS", HTTPMethod: "POST", RoutePath: "/stats",
		Description: "Gửi các chỉ số của 1 cuộc đua (quãng đường, bốc đầu, cắt đuôi cảnh sát, nitro, té xe) để cộng dồn thống kê và tính tiến độ nhiệm vụ/thành tựu. Gọi 1 lần sau mỗi cuộc đua, kể cả không về đích.",
		AuthLevel:   "APP_SIGN_USER_JWT", RequireUserJWT: true,
		RequestSchema: []workspaces.ParamSpec{
			{Name: "map_id", In: "body", Type: "string", Required: true},
			{Name: "race_id", In: "body", Type: "string"},
			{Name: "finished", In: "body", Type: "boolean", Required: true},
			{Name: "distance_m", In: "body", Type: "number", Required: true},
			{Name: "wheelie_s", In: "body", Type: "number"},
			{Name: "kos", In: "body", Type: "number"},
			{Name: "police_escapes", In: "body", Type: "number"},
			{Name: "crashes", In: "body", Type: "number"},
			{Name: "nitro_uses", In: "body", Type: "number"},
		},
		SuccessSample: map[string]interface{}{
			"stats":         map[string]interface{}{"races": 13, "wins": 3, "kos": 43, "distance_km": 186.4, "wheelie_s": 310, "police_escapes": 5},
			"tasks_updated": []interface{}{"daily_ko_5", "ach_km_100"},
		},
		BusinessErrors: []workspaces.BusinessError{
			{Code: "MOTO_STATS_INVALID", HTTPStatus: 422, Message: "Dữ liệu không hợp lệ."},
		},
		Changelog: []workspaces.ChangelogEntry{{Version: "1.0.0", Date: "2026-12-05", Note: "Khởi tạo gửi chỉ số đua."}},
		Handler:   handleReportStats,
	})
}

func handleReportStats(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	userID := currentUserID(c)
	mapID := stringField(body, "map_id")
	raceID := stringField(body, "race_id")
	distanceM := int64(intFieldDefault(body, "distance_m", -1))
	wheelieS := intFieldDefault(body, "wheelie_s", 0)
	kos := intFieldDefault(body, "kos", 0)
	policeEscapes := intFieldDefault(body, "police_escapes", 0)
	crashes := intFieldDefault(body, "crashes", 0)
	nitroUses := intFieldDefault(body, "nitro_uses", 0)

	if distanceM < 0 || distanceM > 200000 || wheelieS < 0 || wheelieS > 3600 || kos < 0 || kos > 200 ||
		policeEscapes < 0 || policeEscapes > 50 || crashes < 0 || crashes > 200 || nitroUses < 0 || nitroUses > 500 {
		return nil, errInvalidStats
	}
	if _, aerr := loadMap(c, tx, mapID); aerr != nil {
		return nil, aerr
	}
	if raceID != "" {
		var timeMs int
		if err := tx.QueryRow(c.Context(), `SELECT time_ms FROM races WHERE id = $1 AND user_id = $2`, raceID, userID).Scan(&timeMs); err == nil {
			if wheelieS > timeMs/1000+1 {
				return nil, errInvalidStats
			}
		}
	}

	snapshot, aerr := applyUserStatsFromReport(c, tx, userID, distanceM, wheelieS, kos, policeEscapes, crashes, nitroUses)
	if aerr != nil {
		return nil, aerr
	}
	tasksUpdated, aerr := updateTaskProgress(c, tx, userID, snapshot)
	if aerr != nil {
		return nil, aerr
	}

	return map[string]interface{}{
		"stats": map[string]interface{}{
			"races": snapshot.races, "wins": snapshot.wins, "kos": snapshot.kos,
			"distance_km": float64(snapshot.distanceM) / 1000.0, "wheelie_s": snapshot.wheelieS, "police_escapes": snapshot.policeEscapes,
		},
		"tasks_updated": tasksUpdated,
	}, nil
}
