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

// Registry cho phép đăng ký business logic riêng theo từng cặp (app_code, endpoint_code),
// tương ứng cấu trúc thư mục "internal/workspaces/{app_code}/handler_{endpoint_code}.go"
// mô tả ở mục 8.1 tài liệu Kiến trúc. Khi chưa có handler riêng, Gateway dùng
// genericDemoHandler để minh họa luồng Workspace Isolation vẫn hoạt động đúng.
type Registry struct {
	handlers map[string]map[string]HandlerFunc
}

func NewRegistry() *Registry {
	return &Registry{handlers: map[string]map[string]HandlerFunc{}}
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

// GenericDemoHandler trả lại success_sample đã khai báo khi tạo endpoint (nếu có),
// hoặc một payload mặc định xác nhận request đã đi qua toàn bộ chuỗi bảo mật & cô lập
// schema thành công. Dùng cho mọi endpoint chưa gắn business logic tùy biến.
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
