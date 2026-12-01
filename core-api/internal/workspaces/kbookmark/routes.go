// Package kbookmark khai báo toàn bộ API cho extension K-Bookmark, theo đúng bộ Order
// Format do App gửi (email/password auth, đồng bộ bookmark, đồng bộ mã MFA mã hoá
// zero-knowledge). Tài khoản kbookmark hoàn toàn tách biệt — nhờ mô hình multi-tenant sẵn
// có của hệ thống (mỗi app 1 schema Postgres riêng: app_kbookmark), không chia sẻ bảng user
// hay JWT với bất kỳ app nào khác trên cùng Admin Dashboard.
package kbookmark

import (
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/jackc/pgx/v5"

	apperrors "dev1002-api-center/core-api/internal/errors"
	"dev1002-api-center/core-api/internal/workspaces"
)

const appCode = "kbookmark"

func init() {
	// Mở rộng bảng "users" nền tảng (app_template) riêng cho kbookmark: thêm password_hash/
	// display_name/avatar_url, nới rộng email lên 255 ký tự (đề bài), và email là định danh
	// đăng nhập duy nhất (unique, không phân biệt hoa/thường).
	workspaces.RegisterMigration(appCode, `
		ALTER TABLE users ALTER COLUMN email TYPE VARCHAR(255);
		ALTER TABLE users ADD COLUMN IF NOT EXISTS password_hash VARCHAR(255);
		ALTER TABLE users ADD COLUMN IF NOT EXISTS display_name VARCHAR(50);
		ALTER TABLE users ADD COLUMN IF NOT EXISTS avatar_url VARCHAR(500);
		CREATE UNIQUE INDEX IF NOT EXISTS users_email_key ON users (LOWER(email));

		CREATE TABLE IF NOT EXISTS refresh_tokens (
			id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			user_id     UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			token_hash  VARCHAR(64) NOT NULL UNIQUE,
			revoked_at  TIMESTAMPTZ,
			expires_at  TIMESTAMPTZ NOT NULL,
			created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
		);
		CREATE INDEX IF NOT EXISTS refresh_tokens_user_id_idx ON refresh_tokens (user_id);

		CREATE TABLE IF NOT EXISTS bookmark_data (
			user_id     UUID PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
			data        JSONB NOT NULL,
			updated_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
		);

		-- Bảng riêng biệt hoàn toàn khỏi bookmark_data (yêu cầu bắt buộc của
		-- 10_SECURITY_HARDENING_MFA.md, mục Checklist #3) — chứa ciphertext mã TOTP của các
		-- dịch vụ KHÁC mà user dùng, mức nhạy cảm cao hơn hẳn bookmark thông thường.
		CREATE TABLE IF NOT EXISTS mfa_data (
			user_id     UUID PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
			data        JSONB NOT NULL,
			updated_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
		);

		-- Audit log dạng metadata-only (Checklist #6): chỉ userId + thời điểm + hành động,
		-- KHÔNG BAO GIỜ ghi nội dung trường data (dù chỉ là ciphertext).
		CREATE TABLE IF NOT EXISTS mfa_access_log (
			id          BIGSERIAL PRIMARY KEY,
			user_id     UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			action      VARCHAR(10) NOT NULL,
			created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
		);
		CREATE INDEX IF NOT EXISTS mfa_access_log_user_id_idx ON mfa_access_log (user_id);
	`)

	workspaces.RegisterEndpoint(workspaces.EndpointSpec{
		AppCode:      appCode,
		EndpointCode: "PING",
		HTTPMethod:   "GET",
		RoutePath:    "/ping",
		Description:  "Health check — extension gọi trước khi thử các thao tác đồng bộ thật, để báo lỗi sớm nếu server bảo trì / App Sign sai.",
		AuthLevel:    "APP_SIGN",
		SuccessSample: map[string]interface{}{
			"status":     "ok",
			"serverTime": "2026-12-01T10:00:00.000Z",
		},
		Changelog: []workspaces.ChangelogEntry{
			{Version: "1.0.0", Date: "2026-12-01", Note: "Khởi tạo API PING."},
		},
		Handler: handlePing,
	})
}

func handlePing(c *fiber.Ctx, tx pgx.Tx, app *workspaces.AppMeta, ep *workspaces.EndpointMeta, body map[string]interface{}) (interface{}, *apperrors.AppError) {
	return map[string]interface{}{
		"status":     "ok",
		"serverTime": time.Now().UTC().Format("2006-01-02T15:04:05.000Z"),
	}, nil
}
