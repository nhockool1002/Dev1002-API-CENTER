package license

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

// verifyCacheTTL ngắn (2-5 phút) theo đúng thiết kế: Verify không được cache lâu hơn thời
// gian chấp nhận được để 1 revoke/admin edit có hiệu lực thực tế (combine với Invalidate
// gọi tức thời ở RevokeKey/RevokeSubscription/admin handler).
const verifyCacheTTL = 3 * time.Minute

var ErrNotEntitled = errors.New("app_code/identifier không có quyền sử dụng hợp lệ")

func verifyCacheKey(appCode, identifier string) string {
	return "license:verify:" + appCode + ":" + identifier
}

// Verify tra cứu quyền sử dụng hợp lệ của 1 identifier (key_code hoặc user_id subscription)
// cho appCode, ưu tiên Redis cache, rồi mới xuống PostgreSQL. Trả về Entitlement Token đã
// ký (ngắn hạn) thay vì boolean — bắt buộc app tích hợp sau này thẩm định phía server mỗi
// lần, không cache quyền truy cập dài hạn phía client (chống bẻ khoá/patch).
func (s *Store) Verify(ctx context.Context, appCode, identifier, deviceID string) (*Signed, error) {
	cacheKey := verifyCacheKey(appCode, identifier)
	if raw, err := s.redis.Get(ctx, cacheKey).Result(); err == nil {
		var cached signedCache
		if jsonErr := json.Unmarshal([]byte(raw), &cached); jsonErr == nil && time.Now().Unix() < cached.ExpiresAt {
			return s.reissueFromCache(cached, deviceID)
		}
	}

	resolved, err := s.resolveEntitlement(ctx, appCode, identifier)
	if err != nil {
		return nil, err
	}

	s.cacheEntitlement(ctx, cacheKey, resolved)

	payload := EntitlementToken{
		AppCode:      appCode,
		Identifier:   identifier,
		DeviceID:     deviceID,
		PlanCode:     resolved.planCode,
		FeatureFlags: resolved.featureFlags,
	}
	return s.signEntitlement(payload)
}

// resolvedEntitlement là phần dữ liệu đủ để dựng lại Entitlement Token, đã xác minh hợp lệ
// (không hết hạn, không bị revoke) — cái được cache ở Redis dưới dạng JSON thuần (không
// phải chữ ký, vì chữ ký phải luôn có TTL/nonce mới mỗi lần phát hành).
type signedCache struct {
	PlanCode     string                 `json:"plan_code"`
	FeatureFlags map[string]interface{} `json:"feature_flags"`
	ExpiresAt    int64                  `json:"cache_expires_at"`
}

type resolvedEntitlement struct {
	planCode     string
	featureFlags map[string]interface{}
}

func (s *Store) resolveEntitlement(ctx context.Context, appCode, identifier string) (*resolvedEntitlement, error) {
	now := time.Now()

	// 1) Thử như license_keys.key_code trước.
	var status string
	var expiresAt *time.Time
	var flagsRaw []byte
	var planCode string
	err := s.db.Pool.QueryRow(ctx, `
		SELECT k.status, k.expires_at, p.plan_code, p.feature_flags
		FROM core.license_keys k JOIN core.license_plans p ON p.id = k.plan_id
		WHERE k.app_code = $1 AND k.key_code = $2`, appCode, identifier).
		Scan(&status, &expiresAt, &planCode, &flagsRaw)
	if err == nil {
		if status != KeyStatusActive || isKeyExpired(expiresAt, now) {
			return nil, ErrNotEntitled
		}
		var flags map[string]interface{}
		_ = json.Unmarshal(flagsRaw, &flags)
		return &resolvedEntitlement{planCode: planCode, featureFlags: flags}, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return nil, fmt.Errorf("lookup key for verify: %w", err)
	}

	// 2) Không khớp key nào -> thử như license_subscriptions.user_id.
	var subStatus string
	var subExpiresAt *time.Time
	err = s.db.Pool.QueryRow(ctx, `
		SELECT sub.status, sub.expires_at, p.plan_code, p.feature_flags
		FROM core.license_subscriptions sub JOIN core.license_plans p ON p.id = sub.plan_id
		WHERE sub.app_code = $1 AND sub.user_id = $2
		ORDER BY sub.created_at DESC LIMIT 1`, appCode, identifier).
		Scan(&subStatus, &subExpiresAt, &planCode, &flagsRaw)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotEntitled
		}
		return nil, fmt.Errorf("lookup subscription for verify: %w", err)
	}
	if subStatus != SubStatusActive || isKeyExpired(subExpiresAt, now) {
		return nil, ErrNotEntitled
	}
	var flags map[string]interface{}
	_ = json.Unmarshal(flagsRaw, &flags)
	return &resolvedEntitlement{planCode: planCode, featureFlags: flags}, nil
}

func (s *Store) cacheEntitlement(ctx context.Context, cacheKey string, r *resolvedEntitlement) {
	cached := signedCache{PlanCode: r.planCode, FeatureFlags: r.featureFlags, ExpiresAt: time.Now().Add(verifyCacheTTL).Unix()}
	if raw, err := json.Marshal(cached); err == nil {
		s.redis.Set(ctx, cacheKey, raw, verifyCacheTTL)
	}
}

func (s *Store) reissueFromCache(cached signedCache, deviceID string) (*Signed, error) {
	payload := EntitlementToken{PlanCode: cached.PlanCode, FeatureFlags: cached.FeatureFlags, DeviceID: deviceID}
	return s.signEntitlement(payload)
}

func (s *Store) signEntitlement(payload EntitlementToken) (*Signed, error) {
	now := time.Now()
	nonce, err := randomNonce()
	if err != nil {
		return nil, err
	}
	payload.IssuedAt = now.Unix()
	payload.ExpiresAt = now.Add(entitlementTokenTTL).Unix()
	payload.Nonce = nonce

	token, err := signToken(s.signingKey, payload)
	if err != nil {
		return nil, err
	}
	return &Signed{Token: token, ExpiresAt: payload.ExpiresAt}, nil
}

// VerifyToken kiểm tra 1 Entitlement Token đã phát hành trước đó còn hợp lệ (chữ ký đúng +
// chưa hết hạn) — dùng bởi app tích hợp sau này ở phía server của chính app đó (họ gọi lại
// Core API hoặc dùng cùng signingSecret để tự thẩm định, tùy mô hình triển khai).
func (s *Store) VerifyToken(token string) (*EntitlementToken, error) {
	return verifyToken(s.signingKey, token)
}

// Invalidate xóa cache Verify cho 1 app_code+identifier — gọi ngay sau Revoke hoặc sau khi
// Admin chỉnh sửa thủ công (issue/extend) để request kế tiếp luôn thấy dữ liệu mới nhất.
func (s *Store) Invalidate(ctx context.Context, appCode, identifier string) {
	s.redis.Del(ctx, verifyCacheKey(appCode, identifier))
}
