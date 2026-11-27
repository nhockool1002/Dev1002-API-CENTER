// Package kapinotes là VÍ DỤ MẪU cho cách 1 ứng dụng tự khai báo API Endpoint của mình
// ngay trong code Go (thay vì Admin gõ tay trên Dashboard). Copy thư mục này sang
// internal/workspaces/{app_code_của_bạn}/ rồi sửa lại cho ứng dụng thật của bạn.
//
// Endpoint khai báo ở đây sẽ TỰ ĐỘNG xuất hiện trong danh sách trên Admin Dashboard
// (mục Danh sách & Tạo App -> Workspace tương ứng) ngay khi server khởi động lại —
// không cần bấm "Khai báo API Endpoint Mới" trên UI nữa. Admin chỉ còn bật/tắt và
// xuất tài liệu cho endpoint đã có sẵn ở đây.
package kapinotes

import (
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/jackc/pgx/v5"

	apperrors "dev1002-api-center/core-api/internal/errors"
	"dev1002-api-center/core-api/internal/workspaces"
)

const appCode = "kapinotes"

func init() {
	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode:      appCode,
		EndpointCode: "PING",
		HTTPMethod:   "GET",
		RoutePath:    "/ping",
		Description:  "Kiểm tra kết nối & xác thực chữ ký — trả về giờ máy chủ.",
		AuthLevel:    "APP_SIGN",
		SuccessSample: map[string]interface{}{
			"server_time": "2026-11-27T23:40:00Z",
			"app_code":    appCode,
		},
		Handler: handlePing,
	})
}

func handlePing(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	return map[string]interface{}{
		"server_time": time.Now().UTC().Format(time.RFC3339),
		"app_code":    app.AppCode,
	}, nil
}
