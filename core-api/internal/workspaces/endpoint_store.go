package workspaces

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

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

// MatchRoutePath so khớp 1 route_path khai báo trong code — có thể chứa tham số động dạng
// ":name" (VD: "/documents/:id/download") — với đường dẫn thực tế của request (VD:
// "/documents/0f3c.../download"). Yêu cầu cùng số segment; mọi segment tĩnh phải khớp y
// nguyên, segment ":name" khớp với bất kỳ giá trị không rỗng và được trả về trong map.
// Dùng bởi GetEndpoint khi không có route tĩnh khớp chính xác (xem bên dưới).
func MatchRoutePath(pattern, actual string) (bool, map[string]string) {
	patternSegs := strings.Split(strings.Trim(pattern, "/"), "/")
	actualSegs := strings.Split(strings.Trim(actual, "/"), "/")
	if len(patternSegs) != len(actualSegs) {
		return false, nil
	}
	params := map[string]string{}
	for i, ps := range patternSegs {
		as := actualSegs[i]
		if strings.HasPrefix(ps, ":") {
			if as == "" {
				return false, nil
			}
			params[strings.TrimPrefix(ps, ":")] = as
			continue
		}
		if ps != as {
			return false, nil
		}
	}
	return true, params
}

type cachedEndpoint struct {
	Meta   EndpointMeta      `json:"meta"`
	Params map[string]string `json:"params,omitempty"`
}

// GetEndpoint tra cứu endpoint theo app_id + method + đường dẫn thực tế của request
// (cache-aside qua Redis, khóa theo đúng đường dẫn thực tế đã gọi). Ưu tiên khớp chính xác
// (route tĩnh, như mọi endpoint hiện có); nếu không có, quét các route của app+method này để
// so khớp theo mẫu ":name" (xem MatchRoutePath) — cho phép route_path khai báo tham số động
// kiểu "/documents/:id" mà vẫn dùng đúng 1 route gateway duy nhất (/api/v1/:app_code/*).
// Trả về thêm map tham số động trích được từ path (rỗng với route tĩnh).
func (s *AppStore) GetEndpoint(ctx context.Context, appID, method, path string) (*EndpointMeta, map[string]string, error) {
	key := endpointKey(appID, method, path)
	if raw, err := s.redis.Get(ctx, key).Result(); err == nil {
		var cached cachedEndpoint
		if jsonErr := json.Unmarshal([]byte(raw), &cached); jsonErr == nil {
			return &cached.Meta, cached.Params, nil
		}
	}

	if m, err := s.queryEndpointExact(ctx, appID, method, path); err == nil {
		s.cacheEndpoint(ctx, key, m, nil)
		return m, nil, nil
	} else if !errors.Is(err, ErrEndpointNotFound) {
		return nil, nil, err
	}

	m, params, err := s.queryEndpointByPattern(ctx, appID, method, path)
	if err != nil {
		return nil, nil, err
	}
	s.cacheEndpoint(ctx, key, m, params)
	return m, params, nil
}

const endpointSelectColumns = `e.id, e.app_id, e.endpoint_code, e.http_method, e.route_path, COALESCE(e.description, ''),
	       e.auth_level, e.require_user_jwt, e.is_enabled, e.maintenance, e.raw_body, e.raw_response,
	       e.request_schema, e.success_sample, e.business_errors, e.changelog`

func scanEndpointRow(row interface {
	Scan(dest ...interface{}) error
}) (*EndpointMeta, error) {
	var m EndpointMeta
	var reqSchema, successSample, bizErrors, changelog []byte
	if err := row.Scan(&m.ID, &m.AppID, &m.EndpointCode, &m.HTTPMethod, &m.RoutePath, &m.Description,
		&m.AuthLevel, &m.RequireUserJWT, &m.IsEnabled, &m.Maintenance, &m.RawBody, &m.RawResponse,
		&reqSchema, &successSample, &bizErrors, &changelog); err != nil {
		return nil, err
	}
	_ = json.Unmarshal(reqSchema, &m.RequestSchema)
	_ = json.Unmarshal(bizErrors, &m.BusinessErrors)
	_ = json.Unmarshal(changelog, &m.Changelog)
	m.SuccessSample = successSample
	return &m, nil
}

func (s *AppStore) queryEndpointExact(ctx context.Context, appID, method, path string) (*EndpointMeta, error) {
	row := s.db.Pool.QueryRow(ctx, `
		SELECT `+endpointSelectColumns+`
		FROM core.app_endpoints e
		JOIN core.apps a ON a.id = e.app_id
		WHERE a.app_id = $1 AND e.http_method = $2 AND e.route_path = $3`, appID, method, path)

	m, err := scanEndpointRow(row)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrEndpointNotFound
		}
		return nil, fmt.Errorf("query endpoint: %w", err)
	}
	return m, nil
}

func (s *AppStore) queryEndpointByPattern(ctx context.Context, appID, method, path string) (*EndpointMeta, map[string]string, error) {
	rows, err := s.db.Pool.Query(ctx, `
		SELECT `+endpointSelectColumns+`
		FROM core.app_endpoints e
		JOIN core.apps a ON a.id = e.app_id
		WHERE a.app_id = $1 AND e.http_method = $2`, appID, method)
	if err != nil {
		return nil, nil, fmt.Errorf("query endpoints by pattern: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		m, err := scanEndpointRow(rows)
		if err != nil {
			return nil, nil, fmt.Errorf("scan endpoint row: %w", err)
		}
		if !strings.Contains(m.RoutePath, ":") {
			continue // route tĩnh đã được thử ở queryEndpointExact, không khớp thì bỏ qua.
		}
		if ok, params := MatchRoutePath(m.RoutePath, path); ok {
			return m, params, nil
		}
	}
	return nil, nil, ErrEndpointNotFound
}

func (s *AppStore) cacheEndpoint(ctx context.Context, key string, m *EndpointMeta, params map[string]string) {
	if raw, err := json.Marshal(cachedEndpoint{Meta: *m, Params: params}); err == nil {
		s.redis.Set(ctx, key, raw, cacheTTL)
	}
}

// InvalidateEndpoint xóa cache sau khi Admin sửa/bật-tắt endpoint. path ở đây là route_path
// tĩnh (không tham số) — endpoint có tham số động được cache theo đường dẫn thực tế từng
// request, nên tự hết hạn qua TTL thay vì bị invalidate trực tiếp ở đây.
func (s *AppStore) InvalidateEndpoint(ctx context.Context, appID, method, path string) {
	s.redis.Del(ctx, endpointKey(appID, method, path))
}

// RedisClient expose để admin handlers (rate limit config change, v.v.) có thể dùng trực tiếp khi cần.
func (s *AppStore) RedisClient() *redis.Client { return s.redis }
