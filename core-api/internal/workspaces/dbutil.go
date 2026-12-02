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

// IsForeignKeyViolation báo true nếu lỗi Postgres là vi phạm ràng buộc FOREIGN KEY
// (SQLSTATE 23503) — dùng khi xóa 1 bản ghi đang được tham chiếu ở nơi khác (VD: xóa danh
// mục đang có tài liệu gắn vào) để trả lỗi nghiệp vụ rõ ràng thay vì SYS_INTERNAL_ERROR.
func IsForeignKeyViolation(err error) bool {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		return pgErr.Code == "23503"
	}
	return false
}
