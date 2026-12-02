// mfa.go — GET_MFA_DATA / SAVE_MFA_DATA. Theo đúng checklist bắt buộc trong
// 10_SECURITY_HARDENING_MFA.md: trường "data" LUÔN LÀ CIPHERTEXT mã hoá phía extension
// (zero-knowledge) — backend chỉ validate ĐÚNG SHAPE {iv, data}, không đụng/hiểu nội dung
// thật, không log nội dung dưới bất kỳ hình thức nào, lưu ở bảng riêng (mfa_data, tách khỏi
// bookmark_data), có audit log dạng metadata-only, và rate limit riêng theo user.
package kbookmark

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/jackc/pgx/v5"

	apperrors "dev1002-api-center/core-api/internal/errors"
	"dev1002-api-center/core-api/internal/workspaces"
)

// mfaRateLimitPerSecond khớp debounce ~1.5s phía extension (Checklist #8).
const mfaRateLimitPerSecond = 2

func init() {
	// Data Browser của Admin Dashboard (internal/admin/data.go) tra registry này để KHÔNG
	// BAO GIỜ hiển thị nội dung thật của cột này — chỉ được xoá nguyên dòng nếu cần can
	// thiệp, giữ đúng nguyên tắc zero-knowledge đã chốt (10_SECURITY_HARDENING_MFA.md).
	workspaces.RegisterSensitiveColumn(appCode, "mfa_data", "data")

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode:        appCode,
		EndpointCode:   "GET_MFA_DATA",
		HTTPMethod:     "GET",
		RoutePath:      "/mfa/sync",
		Description:    "Lấy danh sách mã MFA/TOTP đã mã hoá (zero-knowledge, backend không có khả năng giải mã) của user đang gọi.",
		AuthLevel:      "APP_SIGN_USER_JWT",
		RequireUserJWT: true,
		SuccessSample: map[string]interface{}{
			"data":      map[string]interface{}{"iv": "base64-encoded-iv-12-bytes", "data": "base64-encoded-ciphertext"},
			"updatedAt": "2026-12-01T10:00:00.000Z",
		},
		Changelog: []workspaces.ChangelogEntry{
			{Version: "1.0.0", Date: "2026-12-01", Note: "Khởi tạo API lấy dữ liệu MFA mã hoá (zero-knowledge)."},
		},
		Handler: handleGetMFAData,
	})

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode:        appCode,
		EndpointCode:   "SAVE_MFA_DATA",
		HTTPMethod:     "PUT",
		RoutePath:      "/mfa/sync",
		Description:    "Ghi đè toàn bộ danh sách mã MFA/TOTP đã mã hoá của user. Backend chỉ validate đúng shape {iv,data}, không giải mã/hiểu nội dung.",
		AuthLevel:      "APP_SIGN_USER_JWT",
		RequireUserJWT: true,
		RequestSchema: []workspaces.ParamSpec{
			{Name: "data", In: "body", Type: "object", Required: true, Description: `Envelope ciphertext AES-GCM {"iv": string, "data": string}, cả 2 base64 — backend lưu/trả nguyên vẹn.`},
		},
		SuccessSample: map[string]interface{}{
			"data":      map[string]interface{}{"iv": "base64-encoded-iv-12-bytes", "data": "base64-encoded-ciphertext"},
			"updatedAt": "2026-12-01T10:00:05.000Z",
		},
		BusinessErrors: []workspaces.BusinessError{
			{Code: "KBOOKMARK_MFA_001", HTTPStatus: 400, Message: "Dữ liệu gửi lên không hợp lệ."},
		},
		Changelog: []workspaces.ChangelogEntry{
			{Version: "1.0.0", Date: "2026-12-01", Note: "Khởi tạo API lưu dữ liệu MFA mã hoá (zero-knowledge)."},
		},
		Handler: handleSaveMFAData,
	})
}

// checkMFARateLimit áp dụng ~2 request/giây/user (Checklist #8) — tách biệt với
// rate_limit_rpm chung của app (middleware.RateLimiter), vì đây là giới hạn RIÊNG cho 2
// route nhạy cảm này, theo user thật (không theo thiết bị/IP).
func checkMFARateLimit(c *fiber.Ctx, userID string) *apperrors.AppError {
	rdb := workspaces.Redis()
	if rdb == nil {
		return nil
	}
	key := fmt.Sprintf("rl:kbookmark:mfa:%s:%d", userID, time.Now().Unix())
	count, err := rdb.Incr(c.Context(), key).Result()
	if err != nil {
		return apperrors.ErrInternal
	}
	if count == 1 {
		rdb.Expire(c.Context(), key, 2*time.Second)
	}
	if count > mfaRateLimitPerSecond {
		return apperrors.ErrRateLimitExceeded
	}
	return nil
}

// logMFAAccess ghi audit log dạng metadata-only (Checklist #6) — CHỈ userId + thời điểm +
// hành động, không bao giờ ghi nội dung trường data dưới bất kỳ hình thức nào.
func logMFAAccess(c *fiber.Ctx, tx pgx.Tx, userID, action string) {
	_, _ = tx.Exec(c.Context(), `INSERT INTO mfa_access_log (user_id, action) VALUES ($1,$2)`, userID, action)
}

func handleGetMFAData(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	userID, _ := c.Locals("user_id").(string)
	if userID == "" {
		return nil, apperrors.ErrUserTokenInvalid
	}
	if aerr := checkMFARateLimit(c, userID); aerr != nil {
		return nil, aerr
	}

	// Checklist #2: không cache ở tầng nào — khai báo ngay tại tầng app làm phòng thủ sâu,
	// dù CDN/reverse proxy cũng phải được cấu hình bỏ qua cache cho route này.
	c.Set(fiber.HeaderCacheControl, "no-store")

	logMFAAccess(c, tx, userID, "GET")

	var raw []byte
	var updatedAt time.Time
	row := tx.QueryRow(c.Context(), `SELECT data, updated_at FROM mfa_data WHERE user_id = $1`, userID)
	if err := row.Scan(&raw, &updatedAt); err != nil {
		return map[string]interface{}{"data": nil, "updatedAt": nil}, nil
	}

	var data interface{}
	_ = json.Unmarshal(raw, &data)
	return map[string]interface{}{
		"data":      data,
		"updatedAt": updatedAt.UTC().Format("2006-01-02T15:04:05.000Z"),
	}, nil
}

func handleSaveMFAData(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	userID, _ := c.Locals("user_id").(string)
	if userID == "" {
		return nil, apperrors.ErrUserTokenInvalid
	}
	if aerr := checkMFARateLimit(c, userID); aerr != nil {
		return nil, aerr
	}
	c.Set(fiber.HeaderCacheControl, "no-store")

	// Checklist #7: validate ĐÚNG SHAPE {iv: string, data: string}, KHÔNG cố giải mã/hiểu
	// nội dung thật bên trong (không parse được, không cần parse).
	envelope, ok := body["data"].(map[string]interface{})
	if !ok {
		return nil, apperrors.New(400, "KBOOKMARK_MFA_001", "Dữ liệu gửi lên không hợp lệ.")
	}
	iv, ivOK := envelope["iv"].(string)
	cipherData, dataOK := envelope["data"].(string)
	if !ivOK || !dataOK || iv == "" || cipherData == "" {
		return nil, apperrors.New(400, "KBOOKMARK_MFA_001", "Dữ liệu gửi lên không hợp lệ.")
	}

	raw, err := json.Marshal(envelope)
	if err != nil {
		return nil, apperrors.ErrInternal
	}

	var updatedAt time.Time
	row := tx.QueryRow(c.Context(), `
		INSERT INTO mfa_data (user_id, data, updated_at) VALUES ($1,$2,NOW())
		ON CONFLICT (user_id) DO UPDATE SET data = EXCLUDED.data, updated_at = NOW()
		RETURNING updated_at`, userID, raw)
	if err := row.Scan(&updatedAt); err != nil {
		return nil, apperrors.ErrInternal
	}

	logMFAAccess(c, tx, userID, "SAVE")

	return map[string]interface{}{
		"data":      envelope,
		"updatedAt": updatedAt.UTC().Format("2006-01-02T15:04:05.000Z"),
	}, nil
}
