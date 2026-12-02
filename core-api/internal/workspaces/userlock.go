// Package workspaces (userlock.go) — Khoá tài khoản user do vi phạm chính sách, áp dụng
// ĐỒNG NHẤT cho MỌI app (Admin Dashboard -> Data Browser), không cần từng app tự khai báo
// migration/endpoint riêng. Gồm 2 phần:
//
//  1. ApplyUserLockColumns: thêm 3 cột locked_at/locked_reason/locked_by vào bảng "users"
//     của MỌI app đã tồn tại trong core.apps — chạy ở main.go lúc server khởi động, khác
//     RegisterMigration (chỉ áp dụng cho 1 app_code do app đó tự đăng ký). App MỚI tạo sau
//     này cũng có sẵn 3 cột này ngay (xem migrations/app_template/0001_init.sql).
//  2. IsUserLocked: Gateway (internal/middleware/gateway.go: Dispatch) gọi hàm này ngay
//     trong Transaction đã mở đúng schema của app, trước khi chạy Handler, cho MỌI endpoint
//     có require_user_jwt=true — 1 lần duy nhất, tự động áp dụng cho mọi app kể cả app
//     tương lai, không cần sửa code riêng của app đó.
package workspaces

import (
	"context"
	"log"

	"github.com/jackc/pgx/v5"

	"dev1002-api-center/core-api/internal/database"
)

const userLockColumnsSQL = `
	ALTER TABLE users ADD COLUMN IF NOT EXISTS locked_at TIMESTAMPTZ;
	ALTER TABLE users ADD COLUMN IF NOT EXISTS locked_reason VARCHAR(500);
	ALTER TABLE users ADD COLUMN IF NOT EXISTS locked_by VARCHAR(255);
`

// ApplyUserLockColumns chạy userLockColumnsSQL trong schema của MỌI app đang có trong
// core.apps. App chưa có bảng "users" (chưa chạy app_template, trường hợp gần như không
// xảy ra) sẽ chỉ bị ghi log, không chặn server khởi động — giống ApplyMigrations.
func ApplyUserLockColumns(ctx context.Context, db *database.DB) error {
	rows, err := db.Pool.Query(ctx, `SELECT app_code FROM core.apps`)
	if err != nil {
		return err
	}
	var appCodes []string
	for rows.Next() {
		var code string
		if err := rows.Scan(&code); err != nil {
			rows.Close()
			return err
		}
		appCodes = append(appCodes, code)
	}
	rows.Close()

	for _, code := range appCodes {
		schema := database.SchemaName(code)
		err := db.WithAppSchema(ctx, schema, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, userLockColumnsSQL)
			return err
		})
		if err != nil {
			log.Printf("apply user lock columns cho app %q: %v", code, err)
		}
	}
	return nil
}

// IsUserLocked kiểm tra locked_at của 1 user trong schema đã trỏ sẵn (tx.search_path).
// userID không tồn tại (VD: user đã bị Data Browser xoá hẳn) cũng trả locked=true — token
// cũ của user đó không còn hợp lệ để dùng tiếp.
func IsUserLocked(ctx context.Context, tx pgx.Tx, userID string) (bool, error) {
	var lockedAt *string
	err := tx.QueryRow(ctx, `SELECT locked_at::text FROM users WHERE id = $1`, userID).Scan(&lockedAt)
	if err != nil {
		if err == pgx.ErrNoRows {
			return true, nil
		}
		return false, err
	}
	return lockedAt != nil, nil
}
