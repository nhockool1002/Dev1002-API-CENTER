package workspaces

import "github.com/gofiber/fiber/v2"

// PathParam đọc 1 tham số động trích từ route_path dạng ":name" (xem MatchRoutePath ở
// endpoint_store.go), đã được EndpointResolver lưu vào c.Locals("path_params"). Route tĩnh
// hoặc tham số không tồn tại trả về chuỗi rỗng.
func PathParam(c *fiber.Ctx, name string) string {
	params, _ := c.Locals("path_params").(map[string]string)
	return params[name]
}
