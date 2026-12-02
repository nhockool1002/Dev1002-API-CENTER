// Package tramtailieu247 khai báo toàn bộ API cho TramTaiLieu247 — nền tảng chia sẻ tài
// liệu học tập (Module 1: tài liệu + kiểm duyệt bản quyền 2 bước) và phần mềm hỗ trợ học tập
// (Module 2), theo đúng "Order Format — Toàn bộ API cần phát triển" do App gửi (2026-12-02).
//
// Vai trò (role) không phải khái niệm của platform (chỉ có APP_SIGN/APP_SIGN_USER_JWT) nên
// được enforce THỦ CÔNG trong từng Handler bằng cột users.role — xem requireUserRole/
// requireMinRole dưới đây. Khoá/mở tài khoản (ADMIN_SET_USER_STATUS) tái dùng ĐÚNG cơ chế
// locked_at/locked_reason/locked_by sẵn có của platform (internal/workspaces/userlock.go)
// thay vì tự thêm cột status riêng — Dispatch đã tự chặn JWT của user bị khoá ở mọi app.
//
// Theo yêu cầu người dùng: bước "tự quét virus/mã độc" trong Order Format (D2/K3) được BỎ QUA
// hoàn toàn — tài liệu được kiểm tra thủ công trước khi đẩy lên, không có hàng đợi
// pending_antivirus trung gian như ví dụ response trong Order Format.
package tramtailieu247

import (
	"regexp"
	"strings"
	"unicode"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"golang.org/x/text/unicode/norm"

	apperrors "dev1002-api-center/core-api/internal/errors"
	"dev1002-api-center/core-api/internal/workspaces"
)

// newUUID sinh UUID ngẫu nhiên dùng để ghép vào r2_key/slug (tránh đụng tên khi 2 request
// cùng lúc) — không phải khóa chính của bản ghi (Postgres tự gen_random_uuid() cho id).
func newUUID() string {
	return uuid.NewString()
}

// nullableUUID là alias có tên rõ nghĩa hơn của nullableString khi dùng cho cột UUID (ép
// kiểu ::uuid ở phía SQL) — chuỗi rỗng nghĩa là NULL.
func nullableUUID(s string) interface{} {
	return nullableString(s)
}

const appCode = "tramtailieu247"

// Vai trò hệ thống theo đúng Quy ước chung của Order Format.
const (
	roleGuest        = "guest"
	roleMember       = "member"
	roleCollaborator = "collaborator"
	roleEditor       = "editor"
	roleAdmin        = "admin"
)

// Trạng thái tài liệu theo đúng Quy ước chung của Order Format.
const (
	docStatusDraft         = "draft"
	docStatusPendingEditor = "pending_editor"
	docStatusPendingAdmin  = "pending_admin"
	docStatusPublished     = "published"
	docStatusRejected      = "rejected"
)

// userRoleRank cho phép so sánh "role >= collaborator" (member < collaborator < editor < admin)
// đúng như Order Format mô tả ở vài endpoint (VD: D1/D2 "role ≥ collaborator").
var userRoleRank = map[string]int{
	roleMember:       1,
	roleCollaborator: 2,
	roleEditor:       3,
	roleAdmin:        4,
}

func init() {
	workspaces.RegisterMigration(appCode, `
		-- Mở rộng bảng "users" nền tảng (app_template): email/password auth, Google OAuth,
		-- hiển thị, và vai trò nghiệp vụ riêng của TramTaiLieu247.
		ALTER TABLE users ALTER COLUMN email TYPE VARCHAR(255);
		ALTER TABLE users ADD COLUMN IF NOT EXISTS password_hash VARCHAR(255);
		ALTER TABLE users ADD COLUMN IF NOT EXISTS display_name VARCHAR(50);
		ALTER TABLE users ADD COLUMN IF NOT EXISTS avatar_url VARCHAR(500);
		ALTER TABLE users ADD COLUMN IF NOT EXISTS role VARCHAR(20) NOT NULL DEFAULT 'member';
		ALTER TABLE users ADD COLUMN IF NOT EXISTS google_sub VARCHAR(255);
		CREATE UNIQUE INDEX IF NOT EXISTS users_email_key ON users (LOWER(email)) WHERE email IS NOT NULL;
		CREATE UNIQUE INDEX IF NOT EXISTS users_google_sub_key ON users (google_sub) WHERE google_sub IS NOT NULL;

		CREATE TABLE IF NOT EXISTS refresh_tokens (
			id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			user_id     UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			token_hash  VARCHAR(64) NOT NULL UNIQUE,
			revoked_at  TIMESTAMPTZ,
			expires_at  TIMESTAMPTZ NOT NULL,
			created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
		);
		CREATE INDEX IF NOT EXISTS refresh_tokens_user_id_idx ON refresh_tokens (user_id);

		CREATE TABLE IF NOT EXISTS collaborator_requests (
			id            UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			user_id       UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			reason        TEXT,
			school_or_org VARCHAR(255),
			status        VARCHAR(20) NOT NULL DEFAULT 'pending_admin',
			reviewed_at   TIMESTAMPTZ,
			reviewed_by   UUID REFERENCES users(id),
			created_at    TIMESTAMPTZ NOT NULL DEFAULT NOW()
		);
		CREATE UNIQUE INDEX IF NOT EXISTS collaborator_requests_pending_user_idx
			ON collaborator_requests (user_id) WHERE status = 'pending_admin';
	`)
}

// requireUserRole trả lỗi 403 nếu role hiện tại của user không nằm trong allowed.
func requireUserRole(c *fiber.Ctx, tx pgx.Tx, userID string, allowed ...string) *apperrors.AppError {
	role, aerr := currentUserRole(c, tx, userID)
	if aerr != nil {
		return aerr
	}
	for _, a := range allowed {
		if role == a {
			return nil
		}
	}
	return apperrors.New(403, "TRAM_FORBIDDEN_ROLE", "Tài khoản của bạn không có quyền thực hiện thao tác này.")
}

// requireMinRole trả lỗi 403 nếu role hiện tại của user thấp hơn minRole theo userRoleRank
// (dùng cho các endpoint "role ≥ X" thay vì danh sách role cụ thể).
func requireMinRole(c *fiber.Ctx, tx pgx.Tx, userID string, minRole string) (string, *apperrors.AppError) {
	role, aerr := currentUserRole(c, tx, userID)
	if aerr != nil {
		return "", aerr
	}
	if userRoleRank[role] < userRoleRank[minRole] {
		return "", apperrors.New(403, "TRAM_FORBIDDEN_ROLE", "Tài khoản của bạn không có quyền thực hiện thao tác này.")
	}
	return role, nil
}

// currentUserID đọc user_id đã được Dispatch xác thực từ JWT (chỉ có giá trị với endpoint
// RequireUserJWT:true — xem internal/middleware/gateway.go).
func currentUserID(c *fiber.Ctx) string {
	id, _ := c.Locals("user_id").(string)
	return id
}

func currentUserRole(c *fiber.Ctx, tx pgx.Tx, userID string) (string, *apperrors.AppError) {
	var role string
	if err := tx.QueryRow(c.Context(), `SELECT role FROM users WHERE id = $1`, userID).Scan(&role); err != nil {
		return "", apperrors.ErrInternal
	}
	return role, nil
}

func stringField(body map[string]interface{}, key string) string {
	s, _ := body[key].(string)
	return s
}

func boolField(body map[string]interface{}, key string) bool {
	b, _ := body[key].(bool)
	return b
}

func numberField(body map[string]interface{}, key string) (float64, bool) {
	n, ok := body[key].(float64)
	return n, ok
}

func stringSliceField(body map[string]interface{}, key string) []string {
	raw, ok := body[key].([]interface{})
	if !ok {
		return nil
	}
	out := make([]string, 0, len(raw))
	for _, v := range raw {
		if s, ok := v.(string); ok && s != "" {
			out = append(out, s)
		}
	}
	return out
}

var (
	slugNonAlnumRegex = regexp.MustCompile(`[^a-z0-9]+`)
	slugTrimRegex     = regexp.MustCompile(`^-+|-+$`)
	diacriticReplacer = strings.NewReplacer("đ", "d", "Đ", "D")
)

// slugify chuyển 1 chuỗi tiếng Việt có dấu thành dạng URL-safe (bỏ dấu, thường hoá,
// khoảng trắng/ký tự đặc biệt -> dấu gạch ngang). VD: "Đề thi Toán 12" -> "de-thi-toan-12".
func slugify(s string) string {
	s = removeDiacritics(s)
	s = strings.ToLower(s)
	s = slugNonAlnumRegex.ReplaceAllString(s, "-")
	s = slugTrimRegex.ReplaceAllString(s, "")
	if s == "" {
		s = "item"
	}
	return s
}

func removeDiacritics(s string) string {
	s = diacriticReplacer.Replace(s)
	decomposed := norm.NFD.String(s)
	var b strings.Builder
	for _, r := range decomposed {
		if unicode.Is(unicode.Mn, r) {
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}
