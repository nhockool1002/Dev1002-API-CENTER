// Package gamecongthanh (battle.go) — SUBMIT_BATTLE (API 13). Máy chủ TỰ CHẠY LẠI mô phỏng
// (package battlesim — bản Go khớp từng bước với src/sim/battle.ts của FE) từ input client gửi,
// rồi so người thắng và số nhịp: lệch thì accepted=false. Vẫn lưu cả lời khai của client lẫn
// phán quyết của máy chủ để đối soát. Lưu ý: input vẫn do client dựng — bước sau máy chủ sẽ tự
// dựng input từ dữ liệu của mình (xem các API PvP).
package gamecongthanh

import (
	"encoding/json"

	"github.com/gofiber/fiber/v2"
	"github.com/jackc/pgx/v5"

	apperrors "dev1002-api-center/core-api/internal/errors"
	"dev1002-api-center/core-api/internal/workspaces"
	"dev1002-api-center/core-api/internal/workspaces/gamecongthanh/battlesim"
)

func init() {
	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "SUBMIT_BATTLE", HTTPMethod: "POST", RoutePath: "/battles",
		Description: "Báo cáo 1 trận đánh đã diễn ra (raid = bot tấn công thành; assault = người " +
			"chơi tấn công trại bot). Máy chủ chạy lại mô phỏng từ input và so với kết quả client báo: " +
			"khớp thì accepted=true, lệch thì accepted=false (vẫn được lưu để đối soát).",
		AuthLevel: "APP_SIGN_USER_JWT", RequireUserJWT: true,
		RequestSchema: []workspaces.ParamSpec{
			{Name: "kind", In: "body", Type: "string", Required: true, Enum: []string{"raid", "assault"}},
			{Name: "input", In: "body", Type: "object", Required: true},
			{Name: "winner", In: "body", Type: "string", Required: true, Enum: []string{"defender", "attacker"}},
			{Name: "ticks", In: "body", Type: "number", Required: true},
			{Name: "camp_id", In: "body", Type: "string", MaxLength: 40},
		},
		SuccessSample: map[string]interface{}{"accepted": true, "battle_id": "uuid"},
		BusinessErrors: []workspaces.BusinessError{
			{Code: "CITADEL_BATTLE_INVALID_CAMP", HTTPStatus: 422, Message: "camp_id bắt buộc và phải hợp lệ khi kind=assault."},
			{Code: "CITADEL_BATTLE_RATE_LIMIT", HTTPStatus: 429, Message: "Gửi trận đánh quá nhanh, vui lòng thử lại sau."},
			{Code: "CITADEL_BATTLE_INPUT_TOO_LARGE", HTTPStatus: 413, Message: "Dữ liệu trận đánh quá lớn."},
			{Code: "CITADEL_BATTLE_INPUT_INVALID", HTTPStatus: 422, Message: "Dữ liệu trận đánh không hợp lệ."},
		},
		Changelog: []workspaces.ChangelogEntry{
			{Version: "1.0.0", Date: "2026-12-24", Note: "Khởi tạo báo cáo trận đánh."},
			{Version: "1.1.0", Date: "2026-12-24", Note: "Máy chủ tự chạy lại mô phỏng để thẩm định; thêm lỗi CITADEL_BATTLE_INPUT_INVALID."},
		},
		Handler: handleSubmitBattle,
	})
}

// exceedsBattleRateLimit: >=30 trận/giờ/người chơi thì chặn — tách hàm thuần để unit test
// ngưỡng không cần DB (bộ đếm thật lấy từ COUNT(*) battles trong 1 giờ gần nhất).
func exceedsBattleRateLimit(countLastHour int) bool {
	return countLastHour >= battleRateLimitPerHour
}

// battleVerdict là phán quyết của máy chủ về một trận client báo lên.
type battleVerdict struct {
	accepted     bool
	serverWinner string
	serverTicks  int
}

// judgeBattle chạy lại mô phỏng từ input (JSON nguyên văn) và so với lời khai của client.
// Hàm thuần — không đụng DB — để unit test được. Trả lỗi khi input không mô phỏng được.
func judgeBattle(inputJSON []byte, claimedWinner string, claimedTicks int) (battleVerdict, error) {
	var in battlesim.Input
	if err := json.Unmarshal(inputJSON, &in); err != nil {
		return battleVerdict{}, err
	}
	if err := battlesim.Validate(in); err != nil {
		return battleVerdict{}, err
	}
	r := battlesim.Simulate(in)
	return battleVerdict{accepted: r.Winner == claimedWinner && r.Ticks == claimedTicks, serverWinner: r.Winner, serverTicks: r.Ticks}, nil
}

func handleSubmitBattle(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	userID := currentUserID(c)
	kind := stringField(body, "kind")
	input, _ := objectField(body, "input")
	winner := stringField(body, "winner")
	ticks := intFieldDefault(body, "ticks", 0)
	campID := stringField(body, "camp_id")

	if ticks < 1 || ticks > 240 {
		return nil, apperrors.New(422, "VAL_INVALID_PARAMETERS", "ticks phải trong khoảng 1-240.")
	}

	inputJSON, err := json.Marshal(input)
	if err != nil {
		return nil, apperrors.ErrInternal
	}
	if len(inputJSON) > maxBattleInputBytes {
		return nil, apperrors.New(413, "CITADEL_BATTLE_INPUT_TOO_LARGE", "Dữ liệu trận đánh quá lớn.")
	}

	verdict, verr := judgeBattle(inputJSON, winner, ticks)
	if verr != nil {
		return nil, apperrors.New(422, "CITADEL_BATTLE_INPUT_INVALID", "Dữ liệu trận đánh không hợp lệ.")
	}

	var campIDArg interface{}
	if kind == "assault" {
		if campID == "" {
			return nil, apperrors.New(422, "CITADEL_BATTLE_INVALID_CAMP", "camp_id bắt buộc và phải hợp lệ khi kind=assault.")
		}
		var exists bool
		if err := tx.QueryRow(c.Context(), `SELECT EXISTS(SELECT 1 FROM camps WHERE id = $1)`, campID).Scan(&exists); err != nil {
			return nil, apperrors.ErrInternal
		}
		if !exists {
			return nil, apperrors.New(422, "CITADEL_BATTLE_INVALID_CAMP", "camp_id bắt buộc và phải hợp lệ khi kind=assault.")
		}
		campIDArg = campID
	}

	var countLastHour int
	if err := tx.QueryRow(c.Context(),
		`SELECT COUNT(*) FROM battles WHERE user_id = $1 AND created_at > NOW() - INTERVAL '1 hour'`,
		userID).Scan(&countLastHour); err != nil {
		return nil, apperrors.ErrInternal
	}
	if exceedsBattleRateLimit(countLastHour) {
		return nil, apperrors.New(429, "CITADEL_BATTLE_RATE_LIMIT", "Gửi trận đánh quá nhanh, vui lòng thử lại sau.")
	}

	var battleID string
	row := tx.QueryRow(c.Context(), `
		INSERT INTO battles (user_id, kind, input, winner, ticks, camp_id, accepted, server_winner, server_ticks)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)
		RETURNING id`, userID, kind, inputJSON, winner, ticks, campIDArg, verdict.accepted, verdict.serverWinner, verdict.serverTicks)
	if err := row.Scan(&battleID); err != nil {
		return nil, apperrors.ErrInternal
	}

	return map[string]interface{}{"accepted": verdict.accepted, "battle_id": battleID}, nil
}
