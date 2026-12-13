// pro.go — Nhóm "Stampa Pro" (API #63-#67, GĐ2). Chỉ triển khai 2/5 API ở đây:
//
//   - GET_PRO_PLANS (#63): nội dung paywall tĩnh — an toàn, không đụng tiền thật.
//   - GET_MY_SUBSCRIPTION (#65): chỉ ĐỌC trạng thái pro_subscriptions hiện có — an toàn.
//
// CỐ Ý KHÔNG triển khai 3 API còn lại, lý do cụ thể (khác với các gap khác đã ghi nhận trong
// session — đây là rủi ro BẢO MẬT thật, không phải thiếu hạ tầng đơn thuần):
//   - VERIFY_PURCHASE (#64): yêu cầu xác thực signed_transaction (StoreKit 2 JWS) với Apple
//     App Store Server API, hoặc purchase_token với Google Play Developer API — backend này
//     KHÔNG có khoá/thông tin xác thực với 2 dịch vụ đó. Viết endpoint mà "tin" luôn giá trị
//     client gửi lên rồi cấp quyền Pro sẽ tạo lỗ hổng tự-cấp-Pro-miễn-phí (giả JWS/token bất kỳ
//     chuỗi nào cũng được cấp Pro) — KHÔNG được làm vậy dù chỉ cho dev/MVP.
//   - STORE_WEBHOOK_APPLE / STORE_WEBHOOK_GOOGLE (#66-#67): order doc đã tự ghi rõ đây là ngoại
//     lệ xác thực — Apple/Google gọi thẳng, KHÔNG có X-App-ID — nhưng middleware
//     internal/middleware/gateway.go (WorkspaceGuard) hiện bắt buộc X-App-ID cho MỌI request,
//     không có chế độ "no App Sign / custom webhook verify". Cần đổi middleware ở tầng ngoài
//     phạm vi workspace này — đã ghi nhận từ trước, không lặp lại thiết kế có lỗ hổng tương tự.
//
// Khi có khoá App Store Server API / Google Play Developer API thật, bổ sung VERIFY_PURCHASE
// với xác thực JWS/token thật; khi middleware có chế độ auth đặc biệt, bổ sung 2 webhook.
package stampaapp

import (
	"encoding/json"

	"github.com/gofiber/fiber/v2"
	"github.com/jackc/pgx/v5"

	apperrors "dev1002-api-center/core-api/internal/errors"
	"dev1002-api-center/core-api/internal/workspaces"
)

func init() {
	workspaces.RegisterMigration(appCode, `
		INSERT INTO app_configs (key, value) VALUES ('pro_plans_content', '{
			"headline": {"vi": "Nâng cấp Stampa Pro", "en": "Upgrade to Stampa Pro"},
			"plans": [
				{"plan": "monthly", "store_product_id": "stampa_pro_monthly", "trial_days": 7, "badge": null},
				{"plan": "yearly", "store_product_id": "stampa_pro_yearly", "trial_days": 7, "badge": "Tiết kiệm 40%"}
			],
			"compare": [
				{"feature": "Số ảnh/chuyến đi", "free": "50", "pro": "Không giới hạn"},
				{"feature": "Dung lượng ảnh tải lên", "free": "12MB", "pro": "20MB"},
				{"feature": "Nhập chuyến đi từ ảnh cũ", "free": false, "pro": true}
			]
		}'::jsonb) ON CONFLICT (key) DO NOTHING;
	`)

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "GET_PRO_PLANS", HTTPMethod: "GET", RoutePath: "/pro/plans",
		Description: "Nội dung paywall: danh sách gói Pro, bảng so sánh Free/Pro.",
		AuthLevel:   "APP_SIGN",
		Handler:     handleGetProPlans,
	})

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode: appCode, EndpointCode: "GET_MY_SUBSCRIPTION", HTTPMethod: "GET", RoutePath: "/pro/subscription",
		Description: "Trạng thái gói Stampa Pro hiện tại của chính mình.",
		AuthLevel:   "APP_SIGN_USER_JWT", RequireUserJWT: true,
		Handler: handleGetMySubscription,
	})
}

func handleGetProPlans(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	ctx := c.Context()
	var raw []byte
	if err := tx.QueryRow(ctx, `SELECT value FROM app_configs WHERE key = 'pro_plans_content'`).Scan(&raw); err != nil {
		return nil, apperrors.ErrInternal
	}
	var content map[string]interface{}
	if err := json.Unmarshal(raw, &content); err != nil {
		return nil, apperrors.ErrInternal
	}
	locale := localeFrom(c, body)
	if headline, ok := content["headline"].(map[string]interface{}); ok {
		content["headline"] = headline[locale]
	}
	return content, nil
}

func handleGetMySubscription(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	ctx := c.Context()
	userID := currentUserID(c)

	var plan, status, platform *string
	var expiresAt interface{}
	var autoRenew bool
	err := tx.QueryRow(ctx, `SELECT plan, status, platform, expires_at, auto_renew FROM pro_subscriptions WHERE user_id = $1`, userID).
		Scan(&plan, &status, &platform, &expiresAt, &autoRenew)
	if err != nil {
		return map[string]interface{}{
			"is_pro":       false,
			"subscription": map[string]interface{}{"plan": nil, "status": "none", "expires_at": nil, "auto_renew": false, "platform": nil},
		}, nil
	}

	statusStr := "none"
	if status != nil {
		statusStr = *status
	}
	isPro := statusStr == "trial" || statusStr == "active" || statusStr == "grace_period"

	return map[string]interface{}{
		"is_pro": isPro,
		"subscription": map[string]interface{}{
			"plan": plan, "status": statusStr, "expires_at": expiresAt, "auto_renew": autoRenew, "platform": platform,
		},
	}, nil
}
