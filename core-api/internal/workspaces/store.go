// Package workspaces chứa AppStore (cache cấu hình ứng dụng dùng chung giữa
// Admin API và Gateway Middleware) và registry cho phép cắm thêm business logic
// riêng theo từng app (xem cấu trúc "workspaces/zzz/" ở mục 8.1 tài liệu Kiến trúc).
package workspaces

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/redis/go-redis/v9"

	"dev1002-api-center/core-api/internal/cryptoutil"
	"dev1002-api-center/core-api/internal/database"
)

// AppMeta là cấu hình một ứng dụng được cache tại Redis dưới khóa app:meta:{app_id}
// (Hình 1, bước 7 - "Nạp cache cấu hình").
type AppMeta struct {
	AppCode                  string     `json:"app_code"`
	AppName                  string     `json:"app_name"`
	AppID                    string     `json:"app_id"`
	AppSecret                string     `json:"app_secret"`
	SecondarySecret          string     `json:"secondary_secret,omitempty"`
	SecondarySecretExpiresAt *time.Time `json:"secondary_secret_expires_at,omitempty"`
	SchemaName               string     `json:"schema_name"`
	Status                   string     `json:"status"` // ACTIVE | MAINTENANCE | SUSPENDED
	RateLimitRPM             int        `json:"rate_limit_rpm"`
}

const cacheTTL = 10 * time.Minute

type AppStore struct {
	db        *database.DB
	redis     *redis.Client
	encryptor *cryptoutil.Encryptor
}

func NewAppStore(db *database.DB, rdb *redis.Client, enc *cryptoutil.Encryptor) *AppStore {
	return &AppStore{db: db, redis: rdb, encryptor: enc}
}

func metaKey(appID string) string {
	return "app:meta:" + appID
}

var ErrAppNotFound = errors.New("app not found")

// GetByAppID tra cứu cấu hình app theo X-App-ID: Redis trước, PostgreSQL sau (cache-aside).
func (s *AppStore) GetByAppID(ctx context.Context, appID string) (*AppMeta, error) {
	if raw, err := s.redis.Get(ctx, metaKey(appID)).Result(); err == nil {
		var meta AppMeta
		if jsonErr := json.Unmarshal([]byte(raw), &meta); jsonErr == nil {
			return &meta, nil
		}
	}

	row := s.db.Pool.QueryRow(ctx, `
		SELECT app_code, app_name, app_id, app_secret, COALESCE(secondary_secret, ''),
		       secondary_secret_expires_at, schema_name, status, rate_limit_rpm
		FROM core.apps WHERE app_id = $1`, appID)

	var meta AppMeta
	var encSecret, encSecondary string
	if err := row.Scan(&meta.AppCode, &meta.AppName, &meta.AppID, &encSecret, &encSecondary,
		&meta.SecondarySecretExpiresAt, &meta.SchemaName, &meta.Status, &meta.RateLimitRPM); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrAppNotFound
		}
		return nil, fmt.Errorf("query app by app_id: %w", err)
	}

	plainSecret, err := s.encryptor.Decrypt(encSecret)
	if err != nil {
		return nil, fmt.Errorf("decrypt app_secret: %w", err)
	}
	meta.AppSecret = plainSecret
	if encSecondary != "" {
		plainSecondary, err := s.encryptor.Decrypt(encSecondary)
		if err != nil {
			return nil, fmt.Errorf("decrypt secondary_secret: %w", err)
		}
		meta.SecondarySecret = plainSecondary
	}

	s.cache(ctx, &meta)
	return &meta, nil
}

func (s *AppStore) cache(ctx context.Context, meta *AppMeta) {
	if raw, err := json.Marshal(meta); err == nil {
		s.redis.Set(ctx, metaKey(meta.AppID), raw, cacheTTL)
	}
}

// Invalidate xóa cache sau khi Admin thay đổi cấu hình app (xoay khóa, đổi trạng thái, ...)
// để request kế tiếp nạp lại dữ liệu mới nhất từ PostgreSQL.
func (s *AppStore) Invalidate(ctx context.Context, appID string) {
	s.redis.Del(ctx, metaKey(appID))
}

// Refresh nạp lại cache ngay (dùng ngay sau khi tạo app mới - Hình 1 bước 7).
func (s *AppStore) Refresh(ctx context.Context, appID string) error {
	s.Invalidate(ctx, appID)
	_, err := s.GetByAppID(ctx, appID)
	return err
}

func (s *AppStore) Encryptor() *cryptoutil.Encryptor { return s.encryptor }
