// Package motobrawl (progress.go) — Nhóm Tiến trình & Cấu hình: GET_PROGRESS, PUT_PROGRESS,
// GET_CONFIG (18-20 trong motobrawl_api_orders.md).
//
// Lưu ý triển khai PUT_PROGRESS so với Order Format: mục 6 yêu cầu lúc trả 409 phải kèm
// version/updated_at/data hiện tại của máy chủ trong "phần data của response lỗi" — nhưng
// response.Envelope dùng chung toàn hệ thống chỉ có Errors []FieldError ở nhánh lỗi (không có
// Data), và đây là kiểu dùng chung cho MỌI app nên không tự ý đổi riêng cho motobrawl. Do đó
// 409 ở đây chỉ trả thông báo lỗi chuẩn; client cần gọi GET_PROGRESS để lấy lại bản mới nhất
// rồi tự gộp, thay vì nhận kèm trong response lỗi.
package motobrawl

import (
	"encoding/json"

	"github.com/gofiber/fiber/v2"
	"github.com/jackc/pgx/v5"

	apperrors "dev1002-api-center/core-api/internal/errors"
	"dev1002-api-center/core-api/internal/workspaces"
)

const progressMaxBytes = 64 * 1024

func init() {
	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "GET_PROGRESS", HTTPMethod: "GET", RoutePath: "/progress",
		Description: "Lấy tiến trình & cài đặt (kỷ lục, cúp, thống kê, huy hiệu, cài đặt) để đồng bộ giữa các thiết bị.",
		AuthLevel:   "APP_SIGN_USER_JWT", RequireUserJWT: true,
		SuccessSample: map[string]interface{}{"version": 7, "updated_at": "2026-12-04T16:25:00Z", "data": map[string]interface{}{"stats": map[string]interface{}{"races": 12}}},
		Changelog:     []workspaces.ChangelogEntry{{Version: "1.0.0", Date: "2026-12-05", Note: "Khởi tạo lấy tiến trình."}},
		Handler:       handleGetProgress,
	})

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "PUT_PROGRESS", HTTPMethod: "PUT", RoutePath: "/progress",
		Description: "Lưu tiến trình & cài đặt lên máy chủ. Dùng base_version (optimistic locking) để phát hiện ghi đè giữa 2 thiết bị.",
		AuthLevel:   "APP_SIGN_USER_JWT", RequireUserJWT: true,
		RequestSchema: []workspaces.ParamSpec{
			{Name: "data", In: "body", Type: "object", Required: true},
			{Name: "base_version", In: "body", Type: "number", Required: true},
		},
		SuccessSample: map[string]interface{}{"version": 8, "updated_at": "2026-12-04T16:31:00Z"},
		BusinessErrors: []workspaces.BusinessError{
			{Code: "MOTO_PROGRESS_CONFLICT", HTTPStatus: 409, Message: "Dữ liệu đã thay đổi trên thiết bị khác."},
			{Code: "MOTO_PROGRESS_TOO_LARGE", HTTPStatus: 413, Message: "Dữ liệu quá lớn."},
		},
		Changelog: []workspaces.ChangelogEntry{{Version: "1.0.0", Date: "2026-12-05", Note: "Khởi tạo lưu tiến trình."}},
		Handler:   handlePutProgress,
	})

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "GET_CONFIG", HTTPMethod: "GET", RoutePath: "/config",
		Description: "Cấu hình game lúc khởi động: phiên bản tối thiểu, thông báo, bật/tắt tính năng.",
		AuthLevel:   "APP_SIGN",
		SuccessSample: map[string]interface{}{
			"min_build": "v72", "latest_build": "v72", "notice": nil,
			"features": map[string]interface{}{"cheat": false, "forgot_password": false, "leaderboard": true},
		},
		Changelog: []workspaces.ChangelogEntry{{Version: "1.0.0", Date: "2026-12-05", Note: "Khởi tạo lấy cấu hình."}},
		Handler:   handleGetConfig,
	})
}

func handleGetProgress(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	userID := currentUserID(c)
	var version int
	var dataRaw []byte
	var updatedAt interface{}
	err := tx.QueryRow(c.Context(), `SELECT version, data, updated_at FROM progress WHERE user_id = $1`, userID).Scan(&version, &dataRaw, &updatedAt)
	if err != nil {
		if err == pgx.ErrNoRows {
			return map[string]interface{}{"version": 0, "data": nil}, nil
		}
		return nil, apperrors.ErrInternal
	}
	var data interface{}
	if len(dataRaw) > 0 {
		_ = json.Unmarshal(dataRaw, &data)
	}
	return map[string]interface{}{"version": version, "updated_at": updatedAt, "data": data}, nil
}

func handlePutProgress(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	userID := currentUserID(c)
	data, _ := body["data"].(map[string]interface{})
	baseVersion := intFieldDefault(body, "base_version", -1)
	if baseVersion < 0 {
		return nil, apperrors.New(422, "VAL_INVALID_PARAMETERS", "base_version phải là số nguyên >= 0.")
	}

	dataJSON, err := json.Marshal(data)
	if err != nil {
		return nil, apperrors.ErrInternal
	}
	if len(dataJSON) > progressMaxBytes {
		return nil, apperrors.New(413, "MOTO_PROGRESS_TOO_LARGE", "Dữ liệu quá lớn.")
	}

	var newVersion int
	var updatedAt interface{}
	row := tx.QueryRow(c.Context(), `
		UPDATE progress SET data = $1, version = version + 1, updated_at = NOW()
		WHERE user_id = $2 AND version = $3 RETURNING version, updated_at`, dataJSON, userID, baseVersion)
	if err := row.Scan(&newVersion, &updatedAt); err == nil {
		return map[string]interface{}{"version": newVersion, "updated_at": updatedAt}, nil
	}

	if baseVersion == 0 {
		row := tx.QueryRow(c.Context(), `
			INSERT INTO progress (user_id, version, data, updated_at) VALUES ($1,1,$2,NOW())
			ON CONFLICT (user_id) DO NOTHING RETURNING version, updated_at`, userID, dataJSON)
		if err := row.Scan(&newVersion, &updatedAt); err == nil {
			return map[string]interface{}{"version": newVersion, "updated_at": updatedAt}, nil
		}
	}

	return nil, apperrors.New(409, "MOTO_PROGRESS_CONFLICT", "Dữ liệu đã thay đổi trên thiết bị khác.")
}

func handleGetConfig(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	rows, err := tx.Query(c.Context(), `SELECT key, value FROM app_config`)
	if err != nil {
		return nil, apperrors.ErrInternal
	}
	defer rows.Close()

	result := map[string]interface{}{"min_build": nil, "latest_build": nil, "notice": nil, "features": map[string]interface{}{}}
	for rows.Next() {
		var key string
		var valueRaw []byte
		if err := rows.Scan(&key, &valueRaw); err != nil {
			return nil, apperrors.ErrInternal
		}
		var value interface{}
		_ = json.Unmarshal(valueRaw, &value)
		result[key] = value
	}

	// GET_CONFIG không bắt buộc đăng nhập (AuthLevel APP_SIGN), nhưng nếu client ĐÃ gửi kèm
	// access_token hợp lệ (xem middleware/gateway.go Dispatch — giải mã "tuỳ chọn" khi không
	// RequireUserJWT) và tài khoản đó is_admin=true, luôn ép features.cheat=true, đè lên giá
	// trị chung trong app_config (yêu cầu: "tài khoản admin luôn trả về cheat: true").
	if userID := currentUserID(c); userID != "" {
		var isAdmin bool
		if err := tx.QueryRow(c.Context(), `SELECT is_admin FROM users WHERE id = $1`, userID).Scan(&isAdmin); err == nil && isAdmin {
			features, _ := result["features"].(map[string]interface{})
			if features == nil {
				features = map[string]interface{}{}
			}
			features["cheat"] = true
			result["features"] = features
		}
	}
	return result, nil
}
