// Package workspaces (registry.go) — Catalog API theo mã nguồn (Code-as-Source-of-Truth).
//
// Mỗi ứng dụng khai báo endpoint của mình ngay trong code Go, ở package riêng
// internal/workspaces/{app_code}/routes.go, bằng cách gọi workspaces.RegisterEndpoint(...)
// trong hàm init(). Server đọc toàn bộ danh sách này lúc khởi động và tự đồng bộ
// (upsert) vào core.app_endpoints — Admin Dashboard KHÔNG còn khai báo endpoint thủ công,
// chỉ còn xem danh sách, bật/tắt (is_enabled/maintenance) và xuất tài liệu.
package workspaces

import (
	"encoding/json"

	"github.com/gofiber/fiber/v2"
	"github.com/jackc/pgx/v5"

	apperrors "dev1002-api-center/core-api/internal/errors"
)

// HandlerFunc là chữ ký business logic riêng của một Endpoint cụ thể thuộc một App.
// tx đã được mở sẵn với search_path trỏ vào schema riêng của app (Zero Cross-Schema Leakage).
type HandlerFunc func(c *fiber.Ctx, tx pgx.Tx, app *AppMeta, ep *EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError)

// EndpointSpec là "hợp đồng" đầy đủ của 1 endpoint, khai báo trực tiếp trong code Go
// của app sở hữu nó — thay cho việc Admin gõ tay trên UI. Đây là nguồn chân lý duy nhất
// cho method/path/tham số/tài liệu; Admin Dashboard chỉ quản lý trạng thái vận hành
// (is_enabled, maintenance) của endpoint đã có trong catalog này.
type EndpointSpec struct {
	AppCode        string
	EndpointCode   string
	HTTPMethod     string
	RoutePath      string // VD: "/aaa" (chưa gồm /api/v1/{app_code})
	Description    string
	AuthLevel      string // APP_SIGN | APP_SIGN_USER_JWT
	RequireUserJWT bool
	// RawBody: true nghĩa là request body là file nhị phân thuần (Content-Type:
	// application/octet-stream), KHÔNG phải JSON — Dispatch sẽ bỏ qua bước parse/validate
	// JSON và đưa nguyên byte thô (c.Body()) cho Handler tự xử lý. Chữ ký HMAC vẫn tính
	// trên đúng byte thô như mọi endpoint, không bị ảnh hưởng.
	RawBody bool
	// RawResponse: true nghĩa là Handler tự ghi response (c.Send/c.Set header) thay vì trả
	// về data để Dispatch bọc trong envelope JSON chuẩn — dùng khi response là file nhị phân.
	RawResponse    bool
	RequestSchema  []ParamSpec
	SuccessSample  interface{}
	BusinessErrors []BusinessError
	Changelog      []ChangelogEntry
	Handler        HandlerFunc // bắt buộc — business logic thật của endpoint
}

// registeredSpecs gom mọi EndpointSpec được đăng ký qua RegisterEndpoint ở init() của
// các package internal/workspaces/{app_code}. Package-level vì init() chạy trước main(),
// trước khi có bất kỳ *Registry instance nào tồn tại (giống cách database/sql.Register hoạt động).
var registeredSpecs []EndpointSpec

// RegisterEndpoint được gọi trong hàm init() của package internal/workspaces/{app_code}
// để khai báo 1 endpoint và business logic xử lý nó. VD:
//
//	func init() {
//	    workspaces.RegisterEndpoint(workspaces.EndpointSpec{
//	        AppCode: "kapinotes", EndpointCode: "PING", HTTPMethod: "GET", RoutePath: "/ping",
//	        AuthLevel: "APP_SIGN", Handler: handlePing,
//	    })
//	}
func RegisterEndpoint(spec EndpointSpec) {
	registeredSpecs = append(registeredSpecs, spec)
}

// Migration là 1 đoạn SQL idempotent (CREATE ... IF NOT EXISTS / ADD COLUMN IF NOT EXISTS)
// chạy bên trong schema riêng của app_code (search_path đã trỏ đúng, tên bảng không cần
// tiền tố schema). Dùng khi 1 app cần mở rộng cấu trúc bảng nền tảng (VD: thêm cột
// username/password_hash vào bảng users) ngoài bộ migration chuẩn trong app_template.
type Migration struct {
	AppCode string
	SQL     string
}

var registeredMigrations []Migration

// RegisterMigration được gọi trong init() của package internal/workspaces/{app_code},
// cùng chỗ với RegisterEndpoint — xem internal/workspaces/kapinotes/auth.go làm ví dụ.
func RegisterMigration(appCode, sql string) {
	registeredMigrations = append(registeredMigrations, Migration{AppCode: appCode, SQL: sql})
}

// RegisteredMigrations trả về toàn bộ migration riêng-theo-app đã đăng ký (dùng bởi
// ApplyMigrations lúc server khởi động — xem sync.go).
func RegisteredMigrations() []Migration {
	return registeredMigrations
}

// Registry tra cứu handler đã đăng ký theo (app_code, endpoint_code) để Gateway gọi lúc
// xử lý request thật (xem Dispatch ở internal/middleware/gateway.go).
type Registry struct {
	handlers map[string]map[string]HandlerFunc
}

// NewRegistry dựng Registry và tự nạp toàn bộ EndpointSpec đã đăng ký qua RegisterEndpoint
// (từ các package app đã được import — xem cmd/server/main.go).
func NewRegistry() *Registry {
	r := &Registry{handlers: map[string]map[string]HandlerFunc{}}
	for _, spec := range registeredSpecs {
		if spec.Handler != nil {
			r.Register(spec.AppCode, spec.EndpointCode, spec.Handler)
		}
	}
	return r
}

// RegisteredSpecs trả về toàn bộ catalog endpoint đã khai báo trong code (dùng để đồng bộ
// vào core.app_endpoints lúc khởi động — xem SyncEndpoints).
func RegisteredSpecs() []EndpointSpec {
	return registeredSpecs
}

func (r *Registry) Register(appCode, endpointCode string, fn HandlerFunc) {
	if r.handlers[appCode] == nil {
		r.handlers[appCode] = map[string]HandlerFunc{}
	}
	r.handlers[appCode][endpointCode] = fn
}

func (r *Registry) Lookup(appCode, endpointCode string) HandlerFunc {
	if m, ok := r.handlers[appCode]; ok {
		return m[endpointCode]
	}
	return nil
}

// GenericDemoHandler trả lại success_sample khai báo trong EndpointSpec (nếu có), hoặc một
// payload mặc định xác nhận request đã đi qua toàn bộ chuỗi bảo mật & cô lập schema thành
// công. Dùng cho endpoint có trong catalog nhưng chưa gắn Handler thật (trường hợp hiếm vì
// RegisterEndpoint yêu cầu Handler, nhưng vẫn giữ làm lưới an toàn).
func GenericDemoHandler(c *fiber.Ctx, tx pgx.Tx, app *AppMeta, ep *EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	if len(ep.SuccessSample) > 0 {
		var sample interface{}
		if err := json.Unmarshal(ep.SuccessSample, &sample); err == nil {
			return sample, nil
		}
	}
	return map[string]interface{}{
		"app_code":      app.AppCode,
		"schema":        app.SchemaName,
		"endpoint_code": ep.EndpointCode,
		"received":      body,
		"note":          "Chưa gắn business logic riêng cho endpoint này — trả về dữ liệu minh họa (generic handler).",
	}, nil
}
