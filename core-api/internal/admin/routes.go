package admin

import (
	"github.com/gofiber/fiber/v2"

	"dev1002-api-center/core-api/internal/adminauth"
	mw "dev1002-api-center/core-api/internal/middleware"
)

// RegisterRoutes gắn toàn bộ API phục vụ Admin Dashboard dưới tiền tố /admin,
// áp dụng Ma trận Phân quyền RBAC (mục 5 Tài liệu UI/UX) ở từng route.
func (h *Handlers) RegisterRoutes(router fiber.Router, issuer *adminauth.Issuer) {
	admin := router.Group("/admin")

	// SCR-01: công khai, không cần JWT.
	admin.Post("/auth/login", h.Login)

	authed := admin.Group("/", mw.AdminAuth(issuer))

	// SCR-02: Tổng quan hệ thống — mọi role đã đăng nhập đều xem được.
	authed.Get("/overview", h.Overview)

	// SCR-03: Danh sách & Tạo ứng dụng.
	authed.Get("/apps", h.ListApps)
	authed.Post("/apps", mw.RequireRole(adminauth.RoleSuperAdmin), h.CreateApp)
	authed.Get("/apps/:app_code", mw.RequireAppScope(), h.GetApp)

	// SCR-04: Quản lý API Workspace.
	authed.Get("/apps/:app_code/endpoints", mw.RequireAppScope(), h.ListEndpoints)
	authed.Post("/apps/:app_code/endpoints", mw.RequireAppScope(), mw.RequireWrite(), h.CreateEndpoint)
	authed.Get("/apps/:app_code/endpoints/:endpoint_code", mw.RequireAppScope(), h.GetEndpoint)
	authed.Put("/apps/:app_code/endpoints/:endpoint_code", mw.RequireAppScope(), mw.RequireWrite(), h.UpdateEndpoint)
	authed.Patch("/apps/:app_code/endpoints/:endpoint_code/toggle", mw.RequireAppScope(), mw.RequireWrite(), h.ToggleEndpoint)

	// Export API Documents (mục 3): mọi role trong phạm vi app được gán có thể export bản Masked;
	// bản Full Credentials tự chặn Developer bên trong handler (verifyFullCredentialsAuth).
	authed.Post("/apps/:app_code/endpoints/:endpoint_code/export", mw.RequireAppScope(), h.ExportEndpoint)
	authed.Post("/apps/:app_code/export", mw.RequireAppScope(), h.ExportWorkspace)

	// SCR-05: Bảo mật & Chữ ký App — chỉ Super Admin / App Manager (xem Ma trận RBAC).
	security := authed.Group("/apps/:app_code/security", mw.RequireAppScope())
	security.Get("/", h.GetSecurity)
	security.Post("/reveal", mw.RequireRole(adminauth.RoleSuperAdmin, adminauth.RoleAppManager), h.RevealSecret)
	security.Post("/rotate", mw.RequireRole(adminauth.RoleSuperAdmin, adminauth.RoleAppManager), h.RotateSecret)
	security.Put("/status", mw.RequireWrite(), h.UpdateStatus)

	// SCR-06: Signature Simulator & API Tester.
	authed.Post("/tools/simulate", h.Simulate)

	// SCR-07: Nhật ký & Tra cứu Lỗi.
	authed.Get("/logs/requests", h.RequestLogs)
	authed.Get("/logs/audit", mw.RequireRole(adminauth.RoleSuperAdmin), h.AuditLogs)

	// SCR-08: Cấu hình Lưu trữ (Cloudflare R2) — hệ thống dùng chung 1 bucket,
	// mỗi ứng dụng sở hữu 1 folder/prefix riêng. Chỉ Super Admin được xem/sửa cấu hình kết nối.
	authed.Get("/storage/settings", mw.RequireRole(adminauth.RoleSuperAdmin), h.GetStorageSettings)
	authed.Put("/storage/settings", mw.RequireRole(adminauth.RoleSuperAdmin), h.UpdateStorageSettings)
	authed.Post("/storage/test", mw.RequireRole(adminauth.RoleSuperAdmin), h.TestStorageConnection)
	authed.Get("/apps/:app_code/storage/files", mw.RequireAppScope(), h.ListAppStorageFiles)
}
