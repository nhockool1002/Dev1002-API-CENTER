// Package license hiện thực hạ tầng Cấp phép & Quyền sử dụng (License/Entitlement)
// dùng chung cho mọi ứng dụng — mô hình theo workspaces.AppStore (cache-aside Redis,
// mã hoá dữ liệu nhạy cảm bằng cryptoutil.Encryptor) nhưng cho dữ liệu trong core schema.
// Package này KHÔNG có route HTTP; xem internal/admin/license.go cho tầng Admin API.
package license

import "time"

// Plan type values.
const (
	PlanOneTimeKey   = "one_time_key"
	PlanSubscription = "subscription"
)

// License key status values.
const (
	KeyStatusUnused  = "unused"
	KeyStatusActive  = "active"
	KeyStatusRevoked = "revoked"
	KeyStatusExpired = "expired"
)

// Subscription status values.
const (
	SubStatusActive    = "active"
	SubStatusExpired   = "expired"
	SubStatusCancelled = "cancelled"
)

type Plan struct {
	ID           string                 `json:"id"`
	AppCode      string                 `json:"app_code"`
	PlanCode     string                 `json:"plan_code"`
	Name         string                 `json:"name"`
	Type         string                 `json:"type"`
	MaxDevices   int                    `json:"max_devices"`
	DurationDays *int                   `json:"duration_days"`
	FeatureFlags map[string]interface{} `json:"feature_flags"`
	IsActive     bool                   `json:"is_active"`
	CreatedAt    time.Time              `json:"created_at"`
}

type Key struct {
	ID                string     `json:"id"`
	PlanID            string     `json:"plan_id"`
	AppCode           string     `json:"app_code"`
	KeyCode           string     `json:"key_code"`
	Status            string     `json:"status"`
	MaxActivations    int        `json:"max_activations"`
	ActiveActivations int        `json:"active_activations"`
	IssuedToUserID    *string    `json:"issued_to_user_id"`
	CreatedAt         time.Time  `json:"created_at"`
	ActivatedAt       *time.Time `json:"activated_at"`
	ExpiresAt         *time.Time `json:"expires_at"`
	RevokedAt         *time.Time `json:"revoked_at"`
	RevokedReason     *string    `json:"revoked_reason"`
}

type Activation struct {
	ID             string     `json:"id"`
	LicenseKeyID   string     `json:"license_key_id"`
	DeviceID       string     `json:"device_id"`
	ActivatedAt    time.Time  `json:"activated_at"`
	LastVerifiedAt *time.Time `json:"last_verified_at"`
	DeactivatedAt  *time.Time `json:"deactivated_at"`
}

type Subscription struct {
	ID        string     `json:"id"`
	AppCode   string     `json:"app_code"`
	UserID    string     `json:"user_id"`
	PlanID    string     `json:"plan_id"`
	Status    string     `json:"status"`
	StartedAt time.Time  `json:"started_at"`
	ExpiresAt *time.Time `json:"expires_at"`
	AutoRenew bool       `json:"auto_renew"`
	Source    string     `json:"source"`
	CreatedAt time.Time  `json:"created_at"`
}

// EntitlementToken là kết quả thành công của Verify — chữ ký ngắn hạn (HMAC), KHÔNG
// phải boolean đơn thuần, để bất kỳ app nào tích hợp sau này đều phải tự thẩm định quyền
// qua server (chống bẻ khoá/patch client) thay vì tin vào 1 cờ phía client.
type EntitlementToken struct {
	AppCode      string                 `json:"app_code"`
	Identifier   string                 `json:"identifier"` // key_code hoặc user_id (subscription)
	DeviceID     string                 `json:"device_id,omitempty"`
	PlanCode     string                 `json:"plan_code"`
	FeatureFlags map[string]interface{} `json:"feature_flags"`
	IssuedAt     int64                  `json:"iat"`
	ExpiresAt    int64                  `json:"exp"`
	Nonce        string                 `json:"nonce"`
}

// Signed là token đã ký, dạng truyền đi: base64url(payload JSON) + "." + hex(HMAC-SHA256).
type Signed struct {
	Token     string `json:"token"`
	ExpiresAt int64  `json:"expires_at"`
}
