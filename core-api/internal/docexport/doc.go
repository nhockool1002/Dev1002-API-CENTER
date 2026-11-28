// Package docexport hiện thực chức năng "Export API Documents" (mục 3 Tài liệu
// UI/UX): tổng hợp 7 phần đặc tả chuẩn cho một Endpoint cụ thể và xuất ra nhiều
// định dạng (Markdown, Postman Collection v2.1, OpenAPI 3.1).
package docexport

import (
	"encoding/json"
	"time"

	"dev1002-api-center/core-api/internal/workspaces"
)

// EndpointDoc gom toàn bộ dữ liệu cần thiết để render tài liệu tích hợp cho 1 API.
type EndpointDoc struct {
	GeneratedAt time.Time

	AppCode string
	AppName string
	BaseURL string // VD: https://api.yourdomain.com

	EndpointCode string
	HTTPMethod   string
	RoutePath    string // VD: /aaa (chưa gồm /api/v1/{app_code})
	Description  string
	AuthLevel    string // APP_SIGN | APP_SIGN_USER_JWT
	RateLimitRPM int
	AppStatus    string

	AppID             string
	AppSecretDisplay  string // placeholder "<YOUR_APP_SECRET>" (masked) hoặc giá trị thật (full)
	CredentialsIsFull bool

	// RawBody: true nghĩa là Request Body là file nhị phân thuần (application/octet-stream),
	// KHÔNG phải JSON — Phần 4 sẽ mô tả theo đúng dạng này thay vì bảng tham số JSON.
	RawBody bool
	// RawResponse: true nghĩa là Response thành công là file nhị phân thuần, không bọc
	// envelope JSON chuẩn — Phần 5 sẽ mô tả Content-Type/Header thay vì mẫu JSON "data".
	RawResponse bool

	Params         []workspaces.ParamSpec
	SuccessSample  json.RawMessage
	BusinessErrors []workspaces.BusinessError
	Changelog      []workspaces.ChangelogEntry
}

func (d EndpointDoc) FullURL() string {
	return d.BaseURL + "/api/v1/" + d.AppCode + d.RoutePath
}

func (d EndpointDoc) FullRoutePath() string {
	return "/api/v1/" + d.AppCode + d.RoutePath
}

var centralErrorCatalog = []struct {
	HTTP    int
	Code    string
	Message string
}{
	{400, "REQ_INVALID_JSON", "Định dạng dữ liệu JSON không hợp lệ."},
	{400, "REQ_MISSING_HEADERS", "Thiếu thông tin xác thực bắt buộc trong Header."},
	{401, "AUTH_INVALID_APP_ID", "Mã định danh ứng dụng (X-App-ID) không tồn tại."},
	{401, "SIG_TIMESTAMP_EXPIRED", "Thời gian yêu cầu hết hạn hoặc lệch quá mức."},
	{401, "SIG_NONCE_REUSED", "Mã định danh gói tin (X-Nonce) đã được sử dụng."},
	{401, "SIG_VERIFICATION_FAILED", "Chữ ký số xác thực (X-Signature) không hợp lệ."},
	{401, "AUTH_USER_TOKEN_INVALID", "Phiên đăng nhập người dùng không hợp lệ/hết hạn."},
	{403, "WSP_CROSS_ACCESS_DENIED", "Ứng dụng không có quyền truy cập workspace này."},
	{403, "WSP_APP_SUSPENDED", "Ứng dụng tạm thời bị đình chỉ truy cập hệ thống."},
	{404, "WSP_ENDPOINT_NOT_FOUND", "Endpoint không tồn tại hoặc chưa kích hoạt."},
	{422, "VAL_INVALID_PARAMETERS", "Dữ liệu đầu vào không thỏa mãn điều kiện kiểm tra."},
	{429, "RATE_LIMIT_EXCEEDED", "Tần suất gửi yêu cầu vượt quá giới hạn cho phép."},
	{503, "WSP_APP_MAINTENANCE", "Hệ thống của ứng dụng đang bảo trì."},
	{500, "SYS_INTERNAL_ERROR", "Đã xảy ra lỗi xử lý nội bộ trên máy chủ."},
}
