// Package workspaces (sensitive.go) — danh mục cột "zero-knowledge": nội dung mã hoá
// đầu cuối mà backend/Admin KHÔNG BAO GIỜ được hiển thị dạng rõ, dù trong Data Browser của
// Admin Dashboard (xem internal/admin/data.go). App tự khai báo cột nào thuộc loại này
// ngay trong init() của mình (cùng chỗ RegisterEndpoint/RegisterMigration) — ví dụ
// internal/workspaces/kbookmark/mfa.go đăng ký cột "data" của bảng "mfa_data". Hàng chứa
// cột nhạy cảm vẫn XEM ĐƯỢC (các cột khác) và XOÁ ĐƯỢC nguyên dòng — chỉ riêng giá trị cột
// đó bị che, và không cho sửa qua Data Browser.
package workspaces

type SensitiveColumn struct {
	AppCode string
	Table   string
	Column  string
}

var registeredSensitiveColumns []SensitiveColumn

// RegisterSensitiveColumn đánh dấu 1 cột của 1 bảng thuộc 1 app là nội dung mã hoá
// zero-knowledge — xem mô tả package ở trên.
func RegisterSensitiveColumn(appCode, table, column string) {
	registeredSensitiveColumns = append(registeredSensitiveColumns, SensitiveColumn{appCode, table, column})
}

// SensitiveColumns trả về danh sách cột nhạy cảm đã đăng ký của 1 bảng cụ thể.
func SensitiveColumns(appCode, table string) []string {
	var cols []string
	for _, c := range registeredSensitiveColumns {
		if c.AppCode == appCode && c.Table == table {
			cols = append(cols, c.Column)
		}
	}
	return cols
}
