package workspaces

import "dev1002-api-center/core-api/internal/storage"

// globalStorageStore cho phép business handler (HandlerFunc) của từng app truy cập cấu
// hình/kết nối R2 dùng chung (SCR-08) mà không cần thay đổi chữ ký HandlerFunc để nhận
// thêm tham số — cùng kiểu package-level state như registeredSpecs/registeredMigrations.
var globalStorageStore *storage.Store

// SetStorageStore được gọi đúng 1 lần ở cmd/server/main.go, ngay sau khi dựng storage.Store.
func SetStorageStore(s *storage.Store) {
	globalStorageStore = s
}

// Storage trả về Store R2 dùng chung cho toàn hệ thống để app handler đọc/ghi file riêng
// của mình (key nên bắt đầu bằng AppFolderPrefix(appCode) — xem storage.AppFolderPrefix).
func Storage() *storage.Store {
	return globalStorageStore
}
