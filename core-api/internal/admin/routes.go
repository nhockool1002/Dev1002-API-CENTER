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
	authed.Patch("/apps/:app_code", mw.RequireAppScope(), mw.RequireWrite(), h.UpdateApp)

	// SCR-04: Quản lý API Workspace. Endpoint được khai báo trong code (xem
	// internal/workspaces/{app_code}/routes.go) và tự đồng bộ lúc server khởi động —
	// Admin chỉ xem danh sách, bật/tắt và xuất tài liệu, không còn khai báo/sửa thủ công.
	authed.Get("/apps/:app_code/endpoints", mw.RequireAppScope(), h.ListEndpoints)
	authed.Get("/apps/:app_code/endpoints/:endpoint_code", mw.RequireAppScope(), h.GetEndpoint)
	authed.Patch("/apps/:app_code/endpoints/:endpoint_code/toggle", mw.RequireAppScope(), mw.RequireWrite(), h.ToggleEndpoint)

	// Export API Documents (mục 3): mọi role trong phạm vi app được gán có thể export bản Masked;
	// bản Full Credentials tự chặn Developer bên trong handler (verifyFullCredentialsAuth).
	authed.Post("/apps/:app_code/endpoints/:endpoint_code/export", mw.RequireAppScope(), h.ExportEndpoint)
	authed.Post("/apps/:app_code/export", mw.RequireAppScope(), h.ExportWorkspace)

	// Order Format: App tải mẫu yêu cầu đặt hàng API mới, điền rồi gửi cho đội dev cài đặt.
	authed.Get("/apps/:app_code/order-format", mw.RequireAppScope(), h.DownloadOrderFormTemplate)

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
	authed.Get("/apps/:app_code/storage/files/content", mw.RequireAppScope(), h.DownloadAppStorageFile)
	authed.Post("/apps/:app_code/storage/files/content", mw.RequireAppScope(), mw.RequireWrite(), h.UploadAppStorageFile)
	authed.Delete("/apps/:app_code/storage/files/content", mw.RequireAppScope(), mw.RequireWrite(), h.DeleteAppStorageFile)

	// Data Browser: truy cập trực tiếp dữ liệu trong schema riêng của app (phân tích/khảo
	// sát) và can thiệp dữ liệu vi phạm chính sách. Xem là RequireAppScope() (mọi role được
	// gán, kể cả Developer, giống xem Endpoints); sửa/xoá/khoá user giới hạn Super Admin
	// & App Manager (giống Reveal/Rotate Secret) — Developer chỉ đọc.
	data := authed.Group("/apps/:app_code/data", mw.RequireAppScope())
	data.Get("/tables", h.ListDataTables)
	data.Get("/tables/:table/rows", h.ListDataRows)
	data.Get("/tables/:table/rows/:id", h.GetDataRow)
	dataWrite := mw.RequireRole(adminauth.RoleSuperAdmin, adminauth.RoleAppManager)
	data.Patch("/tables/:table/rows/:id", dataWrite, h.UpdateDataRow)
	data.Delete("/tables/:table/rows/:id", dataWrite, h.DeleteDataRow)

	authed.Post("/apps/:app_code/users/:user_id/lock", mw.RequireAppScope(), dataWrite, h.LockUser)
	authed.Post("/apps/:app_code/users/:user_id/unlock", mw.RequireAppScope(), dataWrite, h.UnlockUser)

	// Cấp phép & Quyền sử dụng (License/Entitlement) — CMS cross-app, hạ tầng platform mới
	// trong core schema (xem internal/license). Xem như Data Browser: mọi role được gán app
	// xem được; phát hành/thu hồi/gia hạn giới hạn Super Admin & App Manager.
	lic := authed.Group("/apps/:app_code/license", mw.RequireAppScope())
	lic.Get("/plans", h.ListLicensePlans)
	lic.Post("/plans", dataWrite, h.CreateLicensePlan)
	lic.Patch("/plans/:plan_id", dataWrite, h.SetLicensePlanActive)
	lic.Get("/keys", h.ListLicenseKeys)
	lic.Post("/keys/issue", dataWrite, h.IssueLicenseKeys)
	lic.Post("/keys/:key_code/revoke", dataWrite, h.RevokeLicenseKey)
	lic.Get("/subscriptions", h.ListLicenseSubscriptions)
	lic.Post("/subscriptions", dataWrite, h.CreateLicenseSubscription)
	lic.Post("/subscriptions/:subscription_id/extend", dataWrite, h.ExtendLicenseSubscription)
	lic.Post("/subscriptions/:subscription_id/revoke", dataWrite, h.RevokeLicenseSubscription)

	// "Quản trị" (CMS) riêng cho app motobrawl (xem motobrawl.go) — CRUD vật phẩm, điều chỉnh
	// xu, quản lý quyền is_admin. Chỉ có ý nghĩa với app_code=motobrawl (handler tự 404 với
	// app khác); xem như Data Browser: mọi role được gán xem được, ghi/sửa/xoá giới hạn
	// Super Admin & App Manager.
	moto := authed.Group("/apps/:app_code/motobrawl", mw.RequireAppScope())
	moto.Get("/items", h.ListMotobrawlItems)
	moto.Post("/items", dataWrite, h.CreateMotobrawlItem)
	moto.Patch("/items/:item_code", dataWrite, h.UpdateMotobrawlItem)
	moto.Delete("/items/:item_code", dataWrite, h.DeleteMotobrawlItem)
	moto.Get("/users", h.ListMotobrawlUsers)
	moto.Get("/users/detail", h.GetMotobrawlUserDetail)
	moto.Post("/users/:user_id/coins", dataWrite, h.AdjustMotobrawlUserCoins)
	moto.Patch("/users/:user_id/permissions", dataWrite, h.SetMotobrawlUserAdmin)
	moto.Post("/users/give-item", dataWrite, h.GiveMotobrawlItem)
	moto.Post("/users/take-item", dataWrite, h.TakeMotobrawlItem)

	// Đợt 2 (45-55): nhiệm vụ, giải đấu, sự kiện, gửi thư — cùng quy tắc RBAC (xem/ghi) như trên.
	moto.Get("/tasks", h.ListMotobrawlTasks)
	moto.Put("/tasks", dataWrite, h.UpsertMotobrawlTask)
	moto.Get("/tournaments", h.ListMotobrawlTournaments)
	moto.Put("/tournaments", dataWrite, h.UpsertMotobrawlTournament)
	moto.Get("/events", h.ListMotobrawlEvents)
	moto.Put("/events", dataWrite, h.UpsertMotobrawlEvent)
	moto.Post("/mail", dataWrite, h.SendMotobrawlMail)

	// "Quản trị" (CMS) riêng cho app gamecongthanh (xem gamecongthanh.go) — API 14
	// ADMIN_GRANT_KIM_NGAN: tìm người chơi, xem số dư + lịch sử quà, cấp quà Kim Ngân.
	// CHỈ nằm ở control-plane (không qua Gateway /api/v1/gamecongthanh/...) đúng yêu cầu
	// "CMS-only — never called from the game client" của Order Format.
	gct := authed.Group("/apps/:app_code/gamecongthanh", mw.RequireAppScope())
	gct.Get("/players", h.ListGameCongThanhPlayers)
	gct.Get("/players/detail", h.GetGameCongThanhPlayerDetail)
	gct.Post("/players/grant", dataWrite, h.GrantGameCongThanhKimNgan)
}
