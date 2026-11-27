package middleware

import (
	"strings"

	"github.com/gofiber/fiber/v2"

	"dev1002-api-center/core-api/internal/adminauth"
	apperrors "dev1002-api-center/core-api/internal/errors"
	"dev1002-api-center/core-api/internal/response"
)

// AdminAuth xác thực JWT phiên đăng nhập Admin Dashboard gửi qua Authorization: Bearer <token>.
func AdminAuth(issuer *adminauth.Issuer) fiber.Handler {
	return func(c *fiber.Ctx) error {
		header := c.Get(fiber.HeaderAuthorization)
		if !strings.HasPrefix(header, "Bearer ") {
			return response.Fail(c, apperrors.ErrUnauthorized)
		}
		token := strings.TrimPrefix(header, "Bearer ")
		claims, err := issuer.Parse(token)
		if err != nil {
			return response.Fail(c, apperrors.ErrUnauthorized)
		}
		c.Locals("admin_claims", claims)
		return c.Next()
	}
}

// RequireRole giới hạn route chỉ cho các role được liệt kê (VD: chỉ Super Admin).
func RequireRole(roles ...string) fiber.Handler {
	allowed := map[string]bool{}
	for _, r := range roles {
		allowed[r] = true
	}
	return func(c *fiber.Ctx) error {
		claims := c.Locals("admin_claims").(*adminauth.Claims)
		if !allowed[claims.Role] {
			return response.Fail(c, apperrors.ErrForbidden)
		}
		return c.Next()
	}
}

// RequireAppScope đảm bảo App Manager/Developer chỉ thao tác trên app đã được gán
// (tham số route là :app_code). Super Admin luôn được phép.
func RequireAppScope() fiber.Handler {
	return func(c *fiber.Ctx) error {
		claims := c.Locals("admin_claims").(*adminauth.Claims)
		appCode := c.Params("app_code")
		if appCode != "" && !claims.CanAccessApp(appCode) {
			return response.Fail(c, apperrors.ErrForbidden)
		}
		return c.Next()
	}
}

// RequireWrite chặn role Developer (Read-Only theo RBAC) khỏi mọi thao tác ghi dữ liệu.
func RequireWrite() fiber.Handler {
	return func(c *fiber.Ctx) error {
		claims := c.Locals("admin_claims").(*adminauth.Claims)
		if claims.IsReadOnly() {
			return response.Fail(c, apperrors.ErrForbidden)
		}
		return c.Next()
	}
}
