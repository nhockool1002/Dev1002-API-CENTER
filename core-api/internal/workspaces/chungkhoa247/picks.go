// Package chungkhoa247 (picks.go) — API 5/6: POST_TOP_PICKS_HOURLY, GET_TOP_PICKS_LATEST.
// Ghi đè theo horizon (short/long), không giữ lịch sử.
package chungkhoa247

import (
	"encoding/json"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/jackc/pgx/v5"

	apperrors "dev1002-api-center/core-api/internal/errors"
	"dev1002-api-center/core-api/internal/workspaces"
)

const topPicksCount = 50

var (
	errInvalidHorizon   = apperrors.New(422, "CK_INVALID_HORIZON", "horizon phải là short hoặc long.")
	errInvalidPickCount = apperrors.New(422, "CK_INVALID_PICK_COUNT", "Danh sách phải có đúng 50 mã.")
)

func isValidHorizon(h string) bool {
	return h == "short" || h == "long"
}

func init() {
	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "POST_TOP_PICKS_HOURLY", HTTPMethod: "POST", RoutePath: "/picks/hourly",
		Description: "Mỗi giờ, ghi đè Top 50 mã nên đầu tư theo horizon (short/long), kèm điểm số và lý do ngắn.",
		AuthLevel:   "APP_SIGN",
		RequestSchema: []workspaces.ParamSpec{
			{Name: "horizon", In: "body", Type: "string", Required: true, Enum: []string{"short", "long"}},
			{Name: "generated_at", In: "body", Type: "string", Required: true, Description: "ISO 8601."},
			{Name: "picks", In: "body", Type: "array", Required: true, Description: "Đúng 50 phần tử {rank,symbol,score,reason}."},
		},
		SuccessSample: map[string]interface{}{"horizon": "short", "generated_at": "2026-12-09T14:00:00+07:00", "pick_count": 50},
		BusinessErrors: []workspaces.BusinessError{
			{Code: "CK_INVALID_PICK_COUNT", HTTPStatus: 422, Message: "Danh sách phải có đúng 50 mã."},
			{Code: "CK_INVALID_HORIZON", HTTPStatus: 422, Message: "horizon phải là short hoặc long."},
		},
		Changelog: []workspaces.ChangelogEntry{{Version: "1.0.0", Date: "2026-12-09", Note: "Khởi tạo API ghi top picks theo giờ."}},
		Handler:   handlePostTopPicks,
	})

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "GET_TOP_PICKS_LATEST", HTTPMethod: "GET", RoutePath: "/picks/latest",
		Description: "Lấy top picks mới nhất theo horizon.",
		AuthLevel:   "APP_SIGN",
		RequestSchema: []workspaces.ParamSpec{
			{Name: "horizon", In: "query", Type: "string", Required: true, Enum: []string{"short", "long"}},
		},
		SuccessSample: map[string]interface{}{"horizon": "short", "generated_at": "2026-12-09T14:00:00+07:00", "picks": []interface{}{}},
		BusinessErrors: []workspaces.BusinessError{
			{Code: "CK_INVALID_HORIZON", HTTPStatus: 422, Message: "horizon phải là short hoặc long."},
		},
		Changelog: []workspaces.ChangelogEntry{{Version: "1.0.0", Date: "2026-12-09", Note: "Khởi tạo API lấy top picks mới nhất."}},
		Handler:   handleGetTopPicks,
	})
}

func handlePostTopPicks(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	horizon := stringField(body, "horizon")
	if !isValidHorizon(horizon) {
		return nil, errInvalidHorizon
	}

	genAtStr := stringField(body, "generated_at")
	genAt, perr := time.Parse(time.RFC3339, genAtStr)
	if perr != nil {
		return nil, apperrors.New(422, "CK_INVALID_GENERATED_AT", "generated_at không hợp lệ.")
	}

	picksRaw := jsonArrayField(body, "picks")
	if len(picksRaw) != topPicksCount {
		return nil, errInvalidPickCount
	}

	picksJSON, err := json.Marshal(picksRaw)
	if err != nil {
		return nil, apperrors.ErrInternal
	}

	_, err = tx.Exec(c.Context(), `
		INSERT INTO top_picks (horizon, generated_at, picks, updated_at) VALUES ($1,$2,$3,NOW())
		ON CONFLICT (horizon) DO UPDATE SET generated_at = EXCLUDED.generated_at, picks = EXCLUDED.picks, updated_at = NOW()`,
		horizon, genAt, picksJSON)
	if err != nil {
		return nil, apperrors.ErrInternal
	}

	return map[string]interface{}{
		"horizon":      horizon,
		"generated_at": genAt.Format(time.RFC3339),
		"pick_count":   len(picksRaw),
	}, nil
}

func handleGetTopPicks(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	horizon := c.Query("horizon")
	if !isValidHorizon(horizon) {
		return nil, errInvalidHorizon
	}

	var genAt time.Time
	var picksRaw []byte
	row := tx.QueryRow(c.Context(), `SELECT generated_at, picks FROM top_picks WHERE horizon = $1`, horizon)
	if err := row.Scan(&genAt, &picksRaw); err != nil {
		if err == pgx.ErrNoRows {
			return nil, nil // Chưa có top picks nào cho horizon này.
		}
		return nil, apperrors.ErrInternal
	}

	var picks interface{}
	_ = json.Unmarshal(picksRaw, &picks)

	return map[string]interface{}{
		"horizon":      horizon,
		"generated_at": genAt.Format(time.RFC3339),
		"picks":        picks,
	}, nil
}
