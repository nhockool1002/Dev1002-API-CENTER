// Package gamecongthanh (time.go) — GET_SERVER_TIME (API 5): mốc thời gian máy chủ, là nguồn
// chân lý cho mọi đồng hồ đếm ngược trong game (khiên, xây/luyện/hành quân, đợt tấn công bot) —
// chặn gian lận đổi giờ thiết bị.
package gamecongthanh

import (
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/jackc/pgx/v5"

	apperrors "dev1002-api-center/core-api/internal/errors"
	"dev1002-api-center/core-api/internal/workspaces"
)

func init() {
	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "GET_SERVER_TIME", HTTPMethod: "GET", RoutePath: "/time",
		Description:   "Mốc thời gian máy chủ (unix ms) — nguồn chân lý cho mọi đồng hồ đếm ngược trong game.",
		AuthLevel:     "APP_SIGN",
		SuccessSample: map[string]interface{}{"now": 1766592000000},
		Changelog:     []workspaces.ChangelogEntry{{Version: "1.0.0", Date: "2026-12-24", Note: "Khởi tạo lấy giờ máy chủ."}},
		Handler:       handleGetServerTime,
	})
}

func handleGetServerTime(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	return map[string]interface{}{"now": time.Now().UnixMilli()}, nil
}
