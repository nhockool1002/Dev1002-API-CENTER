package workspaces

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/redis/go-redis/v9"
)

// ParamSpec mô tả một tham số đầu vào (Phần 4 - Đặc tả Tham số Đầu vào) được
// Admin khai báo khi tạo/sửa Endpoint, dùng để validate request và để Doc Exporter
// hiển thị bảng tham số.
type ParamSpec struct {
	Name        string   `json:"name"`
	In          string   `json:"in"` // body | query | path
	Type        string   `json:"type"`
	Required    bool     `json:"required"`
	Enum        []string `json:"enum,omitempty"`
	MinLength   int      `json:"min_length,omitempty"`
	MaxLength   int      `json:"max_length,omitempty"`
	Description string   `json:"description,omitempty"`
}

// BusinessError mô tả một mã lỗi nghiệp vụ riêng của endpoint (Phần 6), VD: ZZZ_AAA_001.
type BusinessError struct {
	Code       string `json:"code"`
	HTTPStatus int    `json:"http_status"`
	Message    string `json:"message"`
}

// ChangelogEntry là một dòng Lịch sử Thay đổi (Phần 7).
type ChangelogEntry struct {
	Version string `json:"version"`
	Date    string `json:"date"`
	Note    string `json:"note"`
}

type EndpointMeta struct {
	ID             string           `json:"id"`
	AppID          string           `json:"app_id"`
	EndpointCode   string           `json:"endpoint_code"`
	HTTPMethod     string           `json:"http_method"`
	RoutePath      string           `json:"route_path"`
	Description    string           `json:"description"`
	AuthLevel      string           `json:"auth_level"`
	RequireUserJWT bool             `json:"require_user_jwt"`
	IsEnabled      bool             `json:"is_enabled"`
	Maintenance    bool             `json:"maintenance"`
	RawBody        bool             `json:"raw_body"`
	RawResponse    bool             `json:"raw_response"`
	RequestSchema  []ParamSpec      `json:"request_schema"`
	SuccessSample  json.RawMessage  `json:"success_sample,omitempty"`
	BusinessErrors []BusinessError  `json:"business_errors"`
	Changelog      []ChangelogEntry `json:"changelog"`
}

var ErrEndpointNotFound = errors.New("endpoint not found")

func endpointKey(appID, method, path string) string {
	return fmt.Sprintf("endpoint:%s:%s:%s", appID, method, path)
}

// GetEndpoint tra cứu endpoint theo app_id + method + route_path (cache-aside qua Redis).
func (s *AppStore) GetEndpoint(ctx context.Context, appID, method, path string) (*EndpointMeta, error) {
	key := endpointKey(appID, method, path)
	if raw, err := s.redis.Get(ctx, key).Result(); err == nil {
		var meta EndpointMeta
		if jsonErr := json.Unmarshal([]byte(raw), &meta); jsonErr == nil {
			return &meta, nil
		}
	}

	row := s.db.Pool.QueryRow(ctx, `
		SELECT e.id, e.app_id, e.endpoint_code, e.http_method, e.route_path, COALESCE(e.description, ''),
		       e.auth_level, e.require_user_jwt, e.is_enabled, e.maintenance, e.raw_body, e.raw_response,
		       e.request_schema, e.success_sample, e.business_errors, e.changelog
		FROM core.app_endpoints e
		JOIN core.apps a ON a.id = e.app_id
		WHERE a.app_id = $1 AND e.http_method = $2 AND e.route_path = $3`, appID, method, path)

	var m EndpointMeta
	var reqSchema, successSample, bizErrors, changelog []byte
	if err := row.Scan(&m.ID, &m.AppID, &m.EndpointCode, &m.HTTPMethod, &m.RoutePath, &m.Description,
		&m.AuthLevel, &m.RequireUserJWT, &m.IsEnabled, &m.Maintenance, &m.RawBody, &m.RawResponse,
		&reqSchema, &successSample, &bizErrors, &changelog); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrEndpointNotFound
		}
		return nil, fmt.Errorf("query endpoint: %w", err)
	}
	_ = json.Unmarshal(reqSchema, &m.RequestSchema)
	_ = json.Unmarshal(bizErrors, &m.BusinessErrors)
	_ = json.Unmarshal(changelog, &m.Changelog)
	m.SuccessSample = successSample

	if raw, err := json.Marshal(m); err == nil {
		s.redis.Set(ctx, key, raw, cacheTTL)
	}
	return &m, nil
}

// InvalidateEndpoint xóa cache endpoint sau khi Admin sửa/bật-tắt (cần biết app_id, method, path cũ và mới).
func (s *AppStore) InvalidateEndpoint(ctx context.Context, appID, method, path string) {
	s.redis.Del(ctx, endpointKey(appID, method, path))
}

// RedisClient expose để admin handlers (rate limit config change, v.v.) có thể dùng trực tiếp khi cần.
func (s *AppStore) RedisClient() *redis.Client { return s.redis }
