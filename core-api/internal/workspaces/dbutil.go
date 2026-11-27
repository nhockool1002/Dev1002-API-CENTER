package workspaces

import (
	"errors"

	"github.com/jackc/pgx/v5/pgconn"
)

// IsUniqueViolation báo true nếu lỗi Postgres là vi phạm ràng buộc UNIQUE (SQLSTATE 23505)
// — dùng trong handler của từng app để trả lỗi nghiệp vụ rõ ràng (VD: "username đã tồn
// tại") thay vì rơi vào SYS_INTERNAL_ERROR chung chung.
func IsUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		return pgErr.Code == "23505"
	}
	return false
}
