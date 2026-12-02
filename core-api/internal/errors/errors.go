// Package errors là danh mục Mã lỗi Hệ thống Tập trung (mục 6.2 Tài liệu
// Kiến trúc & Kỹ thuật) dùng chung bởi Gateway Middleware và các Workspace Handler.
package errors

import "fmt"

type AppError struct {
	HTTPStatus int
	Code       string
	Message    string
}

func (e *AppError) Error() string {
	return fmt.Sprintf("%s: %s", e.Code, e.Message)
}

func New(status int, code, message string) *AppError {
	return &AppError{HTTPStatus: status, Code: code, Message: message}
}

var (
	ErrInvalidJSON       = New(400, "REQ_INVALID_JSON", "Định dạng dữ liệu JSON không hợp lệ.")
	ErrMissingHeaders    = New(400, "REQ_MISSING_HEADERS", "Thiếu thông tin xác thực bắt buộc trong Header.")
	ErrInvalidAppID      = New(401, "AUTH_INVALID_APP_ID", "Mã định danh ứng dụng (X-App-ID) không tồn tại.")
	ErrTimestampExpired  = New(401, "SIG_TIMESTAMP_EXPIRED", "Thời gian yêu cầu hết hạn hoặc lệch quá mức.")
	ErrNonceReused       = New(401, "SIG_NONCE_REUSED", "Mã định danh gói tin (X-Nonce) đã được sử dụng.")
	ErrSignatureInvalid  = New(401, "SIG_VERIFICATION_FAILED", "Chữ ký số xác thực (X-Signature) không hợp lệ.")
	ErrUserTokenInvalid  = New(401, "AUTH_USER_TOKEN_INVALID", "Phiên đăng nhập người dùng không hợp lệ/hết hạn.")
	ErrUserAccountLocked = New(403, "AUTH_USER_ACCOUNT_LOCKED", "Tài khoản người dùng đã bị khoá do vi phạm chính sách.")
	ErrCrossAccessDenied = New(403, "WSP_CROSS_ACCESS_DENIED", "Ứng dụng không có quyền truy cập workspace này.")
	ErrAppSuspended      = New(403, "WSP_APP_SUSPENDED", "Ứng dụng tạm thời bị đình chỉ truy cập hệ thống.")
	ErrEndpointNotFound  = New(404, "WSP_ENDPOINT_NOT_FOUND", "Endpoint không tồn tại hoặc chưa kích hoạt.")
	ErrInvalidParameters = New(422, "VAL_INVALID_PARAMETERS", "Dữ liệu đầu vào không thỏa mãn điều kiện kiểm tra.")
	ErrRateLimitExceeded = New(429, "RATE_LIMIT_EXCEEDED", "Tần suất gửi yêu cầu vượt quá giới hạn cho phép.")
	ErrAppMaintenance    = New(503, "WSP_APP_MAINTENANCE", "Hệ thống của ứng dụng đang bảo trì.")
	ErrInternal          = New(500, "SYS_INTERNAL_ERROR", "Đã xảy ra lỗi xử lý nội bộ trên máy chủ.")

	// Admin Dashboard (control-plane) specific
	ErrUnauthorized  = New(401, "ADMIN_UNAUTHORIZED", "Phiên đăng nhập quản trị không hợp lệ hoặc đã hết hạn.")
	ErrInvalidLogin  = New(401, "ADMIN_INVALID_CREDENTIALS", "Email, mật khẩu hoặc mã OTP không chính xác.")
	ErrIPLocked      = New(429, "ADMIN_IP_LOCKED", "IP của bạn đã bị tạm khóa do nhập sai quá nhiều lần.")
	ErrForbidden     = New(403, "ADMIN_FORBIDDEN", "Tài khoản của bạn không có quyền thực hiện thao tác này.")
	ErrNotFound      = New(404, "ADMIN_NOT_FOUND", "Không tìm thấy tài nguyên được yêu cầu.")
	ErrAlreadyExists = New(409, "ADMIN_ALREADY_EXISTS", "Tài nguyên đã tồn tại.")
)
