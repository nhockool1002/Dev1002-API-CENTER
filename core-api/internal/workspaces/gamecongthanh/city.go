// Package gamecongthanh (city.go) — GET_CITY, PUT_CITY, SET_IDENTITY (API 6-8). Các trường
// server-authoritative (kimNgan, colours, identityLocked, shieldUntil, createdAt, grants —
// theo đúng "Cross-cutting rules" của Order Format) KHÔNG BAO GIỜ được tin từ state client gửi
// lên — applyServerTruth luôn ghi đè chúng cả lúc đọc (GET_CITY) lẫn lúc lưu (PUT_CITY) bằng
// dữ liệu máy chủ tự giữ (wallets/identities/wallet_grants), trước khi trả về hoặc persist.
package gamecongthanh

import (
	"encoding/json"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/jackc/pgx/v5"

	apperrors "dev1002-api-center/core-api/internal/errors"
	"dev1002-api-center/core-api/internal/workspaces"
)

func init() {
	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "GET_CITY", HTTPMethod: "GET", RoutePath: "/city",
		Description: "Thành của người chơi đang đăng nhập. Người chơi mới chưa có thành -> {city: null}.",
		AuthLevel:   "APP_SIGN_USER_JWT", RequireUserJWT: true,
		SuccessSample: map[string]interface{}{"city": map[string]interface{}{"version": 3, "revision": 1, "updated_at": "2026-12-24T16:00:00Z", "state": map[string]interface{}{}}},
		Changelog:     []workspaces.ChangelogEntry{{Version: "1.0.0", Date: "2026-12-24", Note: "Khởi tạo lấy thành."}},
		Handler:       handleGetCity,
	})

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "PUT_CITY", HTTPMethod: "PUT", RoutePath: "/city",
		Description: "Lưu thành — gọi sau mỗi thay đổi (xây/luyện/thuế/trận đánh) và khi app vào nền. " +
			"Lần gọi đầu tiên (base_revision=0) tạo thành, ghi nhận thời điểm tạo và khiên tân thủ 24h.",
		AuthLevel: "APP_SIGN_USER_JWT", RequireUserJWT: true,
		RequestSchema: []workspaces.ParamSpec{
			{Name: "state", In: "body", Type: "object", Required: true},
			{Name: "base_revision", In: "body", Type: "number", Required: true},
		},
		SuccessSample: map[string]interface{}{"revision": 2, "updated_at": "2026-12-24T16:05:00Z"},
		BusinessErrors: []workspaces.BusinessError{
			{Code: "CITADEL_CITY_CONFLICT", HTTPStatus: 409, Message: "Thành đã được cập nhật ở thiết bị khác. Vui lòng tải lại."},
			{Code: "CITADEL_CITY_VERSION_UNSUPPORTED", HTTPStatus: 422, Message: "Phiên bản game quá cũ, vui lòng cập nhật."},
			{Code: "CITADEL_CITY_TOO_LARGE", HTTPStatus: 413, Message: "Dữ liệu thành quá lớn."},
		},
		Changelog: []workspaces.ChangelogEntry{{Version: "1.0.0", Date: "2026-12-24", Note: "Khởi tạo lưu thành."}},
		Handler:   handlePutCity,
	})

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "SET_IDENTITY", HTTPMethod: "POST", RoutePath: "/city/identity",
		Description: "Chọn cờ hiệu/quân phục. Lần đầu miễn phí và khoá vĩnh viễn; đổi lại sau đó cần tiêu 1 identity_token.",
		AuthLevel:   "APP_SIGN_USER_JWT", RequireUserJWT: true,
		RequestSchema: []workspaces.ParamSpec{
			{Name: "emblem", In: "body", Type: "string", Required: true, Enum: emblemEnum},
			{Name: "flag", In: "body", Type: "string", Required: true, Enum: flagEnum},
			{Name: "uniform", In: "body", Type: "string", Required: true, Enum: flagEnum},
		},
		SuccessSample: map[string]interface{}{
			"colours":              map[string]interface{}{"emblem": "sun", "flag": "crimson", "uniform": "crimson"},
			"identity_locked":      true,
			"identity_tokens_left": 0,
		},
		BusinessErrors: []workspaces.BusinessError{
			{Code: "CITADEL_IDENTITY_LOCKED", HTTPStatus: 409, Message: "Cờ hiệu đã khoá và bạn chưa có vật phẩm identity_token."},
			{Code: "CITADEL_IDENTITY_NO_CHANGE", HTTPStatus: 422, Message: "Cờ hiệu gửi lên giống hệt hiện tại."},
		},
		Changelog: []workspaces.ChangelogEntry{{Version: "1.0.0", Date: "2026-12-24", Note: "Khởi tạo chọn cờ hiệu."}},
		Handler:   handleSetIdentity,
	})
}

// cityTruth gom mọi trường server-authoritative phải ghi đè lên state client gửi/nhận —
// xem applyServerTruth. trophies/shieldUntilMs KHÔNG được loadCityTruth tự truy vấn (đã có sẵn
// trên chính dòng cities người gọi vừa đọc) — caller tự gán sau khi gọi, xem GET_CITY/PUT_CITY
// và ATTACK_PLAYER (pvp.go, nơi khiên/cúp thay đổi do trận đánh).
type cityTruth struct {
	kimNgan         int64
	hasIdentity     bool
	emblem          string
	flag            string
	uniform         string
	identityLocked  bool
	createdAtMs     int64
	claimedGrantIDs []string
	trophies        int64
	shieldUntilMs   int64
}

func loadCityTruth(c *fiber.Ctx, tx pgx.Tx, userID string, createdAtMs int64) (*cityTruth, *apperrors.AppError) {
	truth := &cityTruth{createdAtMs: createdAtMs}

	var kimNgan int64
	if err := tx.QueryRow(c.Context(), `SELECT kim_ngan FROM wallets WHERE user_id = $1`, userID).Scan(&kimNgan); err != nil && err != pgx.ErrNoRows {
		return nil, apperrors.ErrInternal
	}
	truth.kimNgan = kimNgan

	var emblem, flag, uniform string
	var locked bool
	err := tx.QueryRow(c.Context(), `SELECT emblem, flag, uniform, locked FROM identities WHERE user_id = $1`, userID).
		Scan(&emblem, &flag, &uniform, &locked)
	if err != nil && err != pgx.ErrNoRows {
		return nil, apperrors.ErrInternal
	}
	if err == nil {
		truth.hasIdentity = true
		truth.emblem, truth.flag, truth.uniform, truth.identityLocked = emblem, flag, uniform, locked
	}

	rows, err := tx.Query(c.Context(), `SELECT id FROM wallet_grants WHERE user_id = $1 AND status = 'claimed'`, userID)
	if err != nil {
		return nil, apperrors.ErrInternal
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, apperrors.ErrInternal
		}
		truth.claimedGrantIDs = append(truth.claimedGrantIDs, id)
	}
	return truth, nil
}

// applyServerTruth ghi đè các trường server-authoritative của state TRƯỚC khi trả về (GET_CITY)
// hoặc trước khi persist (PUT_CITY) — colours/identityLocked chỉ bị ghi đè khi đã có identities
// (SET_IDENTITY từng được gọi); chưa có thì giữ nguyên giá trị client gửi vì chưa có "sự thật"
// nào từ máy chủ để áp đặt. trophies/shieldUntil (batch 2, PvP) là cột riêng trên cities (không
// còn suy ra cố định từ createdAtMs+24h — ATTACK_PLAYER có thể kết thúc sớm/cấp thêm khiên).
func applyServerTruth(state map[string]interface{}, truth *cityTruth) {
	state["kimNgan"] = truth.kimNgan
	state["shieldUntil"] = truth.shieldUntilMs
	state["createdAt"] = truth.createdAtMs
	state["trophies"] = truth.trophies
	grants := truth.claimedGrantIDs
	if grants == nil {
		grants = []string{}
	}
	state["grants"] = grants
	if truth.hasIdentity {
		state["colours"] = map[string]interface{}{"emblem": truth.emblem, "flag": truth.flag, "uniform": truth.uniform}
		state["identityLocked"] = truth.identityLocked
	}
}

func handleGetCity(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	userID := currentUserID(c)

	var revision int
	var stateRaw []byte
	var createdAtMs, trophies, shieldUntilMs int64
	var updatedAt interface{}
	err := tx.QueryRow(c.Context(), `SELECT revision, state, created_at_ms, updated_at, trophies, shield_until_ms FROM cities WHERE user_id = $1`, userID).
		Scan(&revision, &stateRaw, &createdAtMs, &updatedAt, &trophies, &shieldUntilMs)
	if err != nil {
		if err == pgx.ErrNoRows {
			return map[string]interface{}{"city": nil}, nil
		}
		return nil, apperrors.ErrInternal
	}

	var state map[string]interface{}
	if err := json.Unmarshal(stateRaw, &state); err != nil {
		return nil, apperrors.ErrInternal
	}
	truth, aerr := loadCityTruth(c, tx, userID, createdAtMs)
	if aerr != nil {
		return nil, aerr
	}
	truth.trophies, truth.shieldUntilMs = trophies, shieldUntilMs
	applyServerTruth(state, truth)

	return map[string]interface{}{"city": map[string]interface{}{
		"version": state["version"], "revision": revision, "updated_at": updatedAt, "state": state,
	}}, nil
}

func handlePutCity(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	userID := currentUserID(c)
	state, _ := objectField(body, "state")
	baseRevision := intFieldDefault(body, "base_revision", -1)
	if baseRevision < 0 {
		return nil, apperrors.New(422, "VAL_INVALID_PARAMETERS", "base_revision phải là số nguyên >= 0.")
	}
	if !isSupportedStateVersion(state) {
		return nil, apperrors.New(422, "CITADEL_CITY_VERSION_UNSUPPORTED", "Phiên bản game quá cũ, vui lòng cập nhật.")
	}

	var storedRevision int
	var storedCreatedAtMs, storedTrophies, storedShieldUntilMs int64
	var storedStateRaw []byte
	var storedUpdatedAt time.Time
	err := tx.QueryRow(c.Context(),
		`SELECT revision, created_at_ms, trophies, shield_until_ms, state, updated_at FROM cities WHERE user_id = $1 FOR UPDATE`, userID).
		Scan(&storedRevision, &storedCreatedAtMs, &storedTrophies, &storedShieldUntilMs, &storedStateRaw, &storedUpdatedAt)
	cityExists := err == nil
	if err != nil && err != pgx.ErrNoRows {
		return nil, apperrors.ErrInternal
	}

	var createdAtMs, trophies, shieldUntilMs int64
	if cityExists {
		if baseRevision != storedRevision {
			return nil, apperrors.New(409, "CITADEL_CITY_CONFLICT", "Thành đã được cập nhật ở thiết bị khác. Vui lòng tải lại.")
		}
		createdAtMs, trophies, shieldUntilMs = storedCreatedAtMs, storedTrophies, storedShieldUntilMs
		if aerr := checkAnticheat(c, tx, userID, storedStateRaw, state, storedUpdatedAt); aerr != nil {
			return nil, aerr
		}
	} else {
		if baseRevision != 0 {
			return nil, apperrors.New(409, "CITADEL_CITY_CONFLICT", "Thành đã được cập nhật ở thiết bị khác. Vui lòng tải lại.")
		}
		createdAtMs = time.Now().UnixMilli()
		trophies = 0
		shieldUntilMs = createdAtMs + newbieShieldMs
	}

	truth, aerr := loadCityTruth(c, tx, userID, createdAtMs)
	if aerr != nil {
		return nil, aerr
	}
	truth.trophies, truth.shieldUntilMs = trophies, shieldUntilMs
	applyServerTruth(state, truth)
	power := cityPower(state)

	stateJSON, err := json.Marshal(state)
	if err != nil {
		return nil, apperrors.ErrInternal
	}
	if len(stateJSON) > maxCityStateBytes {
		return nil, apperrors.New(413, "CITADEL_CITY_TOO_LARGE", "Dữ liệu thành quá lớn.")
	}

	var newRevision int
	var updatedAt interface{}
	if cityExists {
		row := tx.QueryRow(c.Context(), `
			UPDATE cities SET state = $1, revision = revision + 1, power = $4, updated_at = NOW()
			WHERE user_id = $2 AND revision = $3 RETURNING revision, updated_at`,
			stateJSON, userID, baseRevision, power)
		if err := row.Scan(&newRevision, &updatedAt); err != nil {
			return nil, apperrors.New(409, "CITADEL_CITY_CONFLICT", "Thành đã được cập nhật ở thiết bị khác. Vui lòng tải lại.")
		}
	} else {
		row := tx.QueryRow(c.Context(), `
			INSERT INTO cities (user_id, revision, state, created_at_ms, shield_until_ms, power) VALUES ($1, 1, $2, $3, $4, $5)
			RETURNING revision, updated_at`, userID, stateJSON, createdAtMs, shieldUntilMs, power)
		if err := row.Scan(&newRevision, &updatedAt); err != nil {
			return nil, apperrors.ErrInternal
		}
	}

	return map[string]interface{}{"revision": newRevision, "updated_at": updatedAt}, nil
}

// isSupportedStateVersion kiểm tra state.version phải đúng bằng 3 (GameState hiện tại —
// src/game/state.ts của FE repo). Tách hàm thuần để unit test không cần DB.
func isSupportedStateVersion(state map[string]interface{}) bool {
	version, ok := state["version"].(float64)
	return ok && version == 3
}

func handleSetIdentity(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	userID := currentUserID(c)
	emblem := stringField(body, "emblem")
	flag := stringField(body, "flag")
	uniform := stringField(body, "uniform")

	var curEmblem, curFlag, curUniform string
	var locked bool
	err := tx.QueryRow(c.Context(), `SELECT emblem, flag, uniform, locked FROM identities WHERE user_id = $1 FOR UPDATE`, userID).
		Scan(&curEmblem, &curFlag, &curUniform, &locked)
	if err != nil && err != pgx.ErrNoRows {
		return nil, apperrors.ErrInternal
	}
	firstTime := err == pgx.ErrNoRows

	if !firstTime && emblem == curEmblem && flag == curFlag && uniform == curUniform {
		return nil, apperrors.New(422, "CITADEL_IDENTITY_NO_CHANGE", "Cờ hiệu gửi lên giống hệt hiện tại.")
	}

	identityTokensLeft := 0
	if !firstTime {
		var qty int
		err := tx.QueryRow(c.Context(),
			`SELECT qty FROM premium_inventory WHERE user_id = $1 AND item = $2 FOR UPDATE`, userID, identityTokenItem).Scan(&qty)
		if err != nil && err != pgx.ErrNoRows {
			return nil, apperrors.ErrInternal
		}
		if qty < 1 {
			return nil, apperrors.New(409, "CITADEL_IDENTITY_LOCKED", "Cờ hiệu đã khoá và bạn chưa có vật phẩm identity_token.")
		}
		if _, err := tx.Exec(c.Context(),
			`UPDATE premium_inventory SET qty = qty - 1, updated_at = NOW() WHERE user_id = $1 AND item = $2`,
			userID, identityTokenItem); err != nil {
			return nil, apperrors.ErrInternal
		}
		identityTokensLeft = qty - 1
	}

	if _, err := tx.Exec(c.Context(), `
		INSERT INTO identities (user_id, emblem, flag, uniform, locked, updated_at) VALUES ($1,$2,$3,$4,true,NOW())
		ON CONFLICT (user_id) DO UPDATE SET emblem = $2, flag = $3, uniform = $4, locked = true, updated_at = NOW()`,
		userID, emblem, flag, uniform); err != nil {
		return nil, apperrors.ErrInternal
	}

	return map[string]interface{}{
		"colours":              map[string]interface{}{"emblem": emblem, "flag": flag, "uniform": uniform},
		"identity_locked":      true,
		"identity_tokens_left": identityTokensLeft,
	}, nil
}
