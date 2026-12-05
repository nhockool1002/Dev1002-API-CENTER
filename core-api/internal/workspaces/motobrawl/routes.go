// Package motobrawl khai báo toàn bộ API cho Moto Brawl (game đua xe) theo đúng
// "Moto Brawl — Bộ yêu cầu API (20 API)" (motobrawl_api_orders.md) và cấu trúc CSDL đề xuất
// trong motobrawl_database_structure.md (2026-12-04), điều chỉnh cho khớp convention sẵn có
// của dev1002-api-center:
//
//   - Bảng "users" nền tảng (app_template, tạo sẵn khi Workspace được khởi tạo) được MỞ RỘNG
//     bằng ALTER TABLE (như kapinotes/tramtailieu247 đã làm) thay vì tạo bảng users riêng —
//     mỗi app có bảng users của riêng mình trong schema riêng, không dùng chung giữa các app.
//   - Khoá tài khoản (banned) tái dùng ĐÚNG cơ chế locked_at/locked_reason/locked_by sẵn có
//     của platform (internal/workspaces/userlock.go — Dispatch đã tự chặn JWT của user bị khoá
//     ở MỌI app) thay vì tự thêm cột "status" riêng như đề xuất ban đầu trong DB structure —
//     failed_logins vẫn được giữ (đếm số lần sai liên tiếp, hiển thị cho Admin) nhưng việc khoá
//     tài khoản tự động sau N lần sai KHÔNG nằm trong 3 tài liệu gốc nên không tự suy diễn thêm;
//     Admin tự khoá thủ công qua Data Browser khi cần.
package motobrawl

import (
	"regexp"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/golang-jwt/jwt/v5"
	"github.com/jackc/pgx/v5"

	apperrors "dev1002-api-center/core-api/internal/errors"
	"dev1002-api-center/core-api/internal/workspaces"
)

const appCode = "motobrawl"

const (
	accessTokenTTL  = 1 * time.Hour
	refreshTokenTTL = 30 * 24 * time.Hour
)

var (
	usernameRegex = regexp.MustCompile(`^[a-zA-Z0-9_]{3,20}$`)
	emailRegex    = regexp.MustCompile(`^[^\s@]+@[^\s@]+\.[^\s@]+$`)
)

// equipSlots là 6 ô trang bị hợp lệ — mỗi ô nhận đúng 1 item có items.type trùng tên ô.
var equipSlots = map[string]bool{
	"bike": true, "char": true, "weapon": true, "paint": true, "suit": true, "dash": true,
}

func init() {
	// Theo đúng thứ tự FK trong "4. DDL tham khảo" của motobrawl_database_structure.md:
	// users (mở rộng) -> refresh_tokens -> password_resets -> items -> wallets -> inventory ->
	// equipment -> maps -> races -> coin_transactions -> best_times -> progress -> app_config.
	workspaces.RegisterMigration(appCode, `
		ALTER TABLE users ADD COLUMN IF NOT EXISTS username VARCHAR(20);
		ALTER TABLE users ADD COLUMN IF NOT EXISTS username_lower VARCHAR(20);
		ALTER TABLE users ADD COLUMN IF NOT EXISTS email_lower VARCHAR(120);
		ALTER TABLE users ALTER COLUMN email TYPE VARCHAR(120);
		ALTER TABLE users ADD COLUMN IF NOT EXISTS password_hash VARCHAR(255);
		ALTER TABLE users ADD COLUMN IF NOT EXISTS display_name VARCHAR(24);
		ALTER TABLE users ADD COLUMN IF NOT EXISTS failed_logins INT NOT NULL DEFAULT 0;
		ALTER TABLE users ADD COLUMN IF NOT EXISTS last_login_at TIMESTAMPTZ;
		-- is_admin: cờ quyền quản trị duy nhất (theo yêu cầu chỉ cần 1 cấp quyền) — tài khoản
		-- admin luôn nhận features.cheat=true (xem GET_CONFIG ở progress.go) và là tài khoản
		-- duy nhất được gọi ADMIN_RESET_ALL_DATA (xem admin.go).
		ALTER TABLE users ADD COLUMN IF NOT EXISTS is_admin BOOLEAN NOT NULL DEFAULT false;
		CREATE UNIQUE INDEX IF NOT EXISTS users_username_lower_key ON users (username_lower) WHERE username_lower IS NOT NULL;
		CREATE UNIQUE INDEX IF NOT EXISTS users_email_lower_key ON users (email_lower) WHERE email_lower IS NOT NULL;

		CREATE TABLE IF NOT EXISTS refresh_tokens (
			id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			user_id     UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			token_hash  CHAR(64) NOT NULL UNIQUE,
			expires_at  TIMESTAMPTZ NOT NULL,
			revoked_at  TIMESTAMPTZ,
			user_agent  VARCHAR(200),
			created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
		);
		CREATE INDEX IF NOT EXISTS idx_refresh_tokens_user ON refresh_tokens(user_id);

		CREATE TABLE IF NOT EXISTS password_resets (
			id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			user_id     UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			code_hash   CHAR(64) NOT NULL,
			expires_at  TIMESTAMPTZ NOT NULL,
			attempts    INT NOT NULL DEFAULT 0,
			used_at     TIMESTAMPTZ,
			created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
		);
		CREATE INDEX IF NOT EXISTS idx_password_resets_user ON password_resets(user_id, created_at DESC);

		CREATE TABLE IF NOT EXISTS items (
			item_code     VARCHAR(32) PRIMARY KEY,
			type          VARCHAR(12) NOT NULL CHECK (type IN ('bike','char','weapon','gear','supply','upgrade','paint','suit','dash')),
			name          VARCHAR(80) NOT NULL,
			price         BIGINT NOT NULL CHECK (price >= 0),
			level_prices  JSONB,
			sell_price    BIGINT NOT NULL DEFAULT 0 CHECK (sell_price >= 0),
			stackable     BOOLEAN NOT NULL DEFAULT false,
			max_level     INT NOT NULL DEFAULT 0,
			stock         INT CHECK (stock IS NULL OR stock >= 0),
			sellable      BOOLEAN NOT NULL DEFAULT true,
			starter       BOOLEAN NOT NULL DEFAULT false,
			active        BOOLEAN NOT NULL DEFAULT true,
			sort_order    INT NOT NULL DEFAULT 0,
			meta          JSONB,
			created_at    TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			updated_at    TIMESTAMPTZ NOT NULL DEFAULT NOW()
		);
		CREATE INDEX IF NOT EXISTS idx_items_type ON items(type, active, sort_order);

		CREATE TABLE IF NOT EXISTS wallets (
			user_id    UUID PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
			coins      BIGINT NOT NULL DEFAULT 0 CHECK (coins >= 0),
			updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
		);

		CREATE TABLE IF NOT EXISTS inventory (
			user_id     UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			item_code   VARCHAR(32) NOT NULL REFERENCES items(item_code),
			qty         INT NOT NULL DEFAULT 1 CHECK (qty >= 0),
			level       INT NOT NULL DEFAULT 0 CHECK (level >= 0),
			acquired_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			updated_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			PRIMARY KEY (user_id, item_code)
		);

		CREATE TABLE IF NOT EXISTS equipment (
			user_id    UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			slot       VARCHAR(12) NOT NULL CHECK (slot IN ('bike','char','weapon','paint','suit','dash')),
			item_code  VARCHAR(32) NOT NULL REFERENCES items(item_code),
			updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			PRIMARY KEY (user_id, slot)
		);

		CREATE TABLE IF NOT EXISTS maps (
			map_id       VARCHAR(24) PRIMARY KEY,
			name         VARCHAR(60) NOT NULL,
			default_laps INT NOT NULL,
			lap_length_m INT NOT NULL,
			min_lap_ms   INT NOT NULL,
			active       BOOLEAN NOT NULL DEFAULT true
		);

		CREATE TABLE IF NOT EXISTS races (
			id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			user_id         UUID NOT NULL REFERENCES users(id),
			map_id          VARCHAR(24) NOT NULL REFERENCES maps(map_id),
			laps            INT NOT NULL,
			racers          INT NOT NULL,
			rank            INT NOT NULL,
			time_ms         INT NOT NULL CHECK (time_ms > 0),
			kos             INT NOT NULL DEFAULT 0,
			missions_done   JSONB,
			bike_id         VARCHAR(32) NOT NULL,
			build           VARCHAR(20) NOT NULL,
			coins_earned    INT NOT NULL DEFAULT 0,
			idempotency_key VARCHAR(64),
			created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW()
		);
		CREATE INDEX IF NOT EXISTS idx_races_user ON races(user_id, created_at DESC);
		CREATE UNIQUE INDEX IF NOT EXISTS uq_races_idem ON races(user_id, idempotency_key) WHERE idempotency_key IS NOT NULL;

		CREATE TABLE IF NOT EXISTS coin_transactions (
			id              BIGSERIAL PRIMARY KEY,
			user_id         UUID NOT NULL REFERENCES users(id),
			delta           BIGINT NOT NULL,
			balance_after   BIGINT NOT NULL,
			reason          VARCHAR(16) NOT NULL CHECK (reason IN ('buy','sell','upgrade','race_reward','admin')),
			item_code       VARCHAR(32),
			qty             INT,
			race_id         UUID REFERENCES races(id),
			idempotency_key VARCHAR(64),
			created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW()
		);
		CREATE INDEX IF NOT EXISTS idx_coin_tx_user ON coin_transactions(user_id, created_at DESC);
		CREATE UNIQUE INDEX IF NOT EXISTS uq_coin_tx_idem ON coin_transactions(user_id, idempotency_key) WHERE idempotency_key IS NOT NULL;

		CREATE TABLE IF NOT EXISTS best_times (
			user_id    UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			map_id     VARCHAR(24) NOT NULL REFERENCES maps(map_id),
			laps       INT NOT NULL,
			time_ms    INT NOT NULL,
			bike_id    VARCHAR(32) NOT NULL,
			race_id    UUID REFERENCES races(id),
			updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			PRIMARY KEY (user_id, map_id, laps)
		);
		CREATE INDEX IF NOT EXISTS idx_best_times_board ON best_times(map_id, laps, time_ms);

		CREATE TABLE IF NOT EXISTS progress (
			user_id    UUID PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
			version    INT NOT NULL DEFAULT 0,
			data       JSONB,
			updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
		);

		CREATE TABLE IF NOT EXISTS app_config (
			key        VARCHAR(40) PRIMARY KEY,
			value      JSONB NOT NULL,
			updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
		);
	`)
}

// --- Helpers dùng chung giữa các file của package này ---

func currentUserID(c *fiber.Ctx) string {
	id, _ := c.Locals("user_id").(string)
	return id
}

func stringField(body map[string]interface{}, key string) string {
	s, _ := body[key].(string)
	return s
}

func numberField(body map[string]interface{}, key string) (float64, bool) {
	n, ok := body[key].(float64)
	return n, ok
}

func intFieldDefault(body map[string]interface{}, key string, def int) int {
	if n, ok := numberField(body, key); ok {
		return int(n)
	}
	return def
}

func nullableString(s string) interface{} {
	if s == "" {
		return nil
	}
	return s
}

// issueTokenPair cấp access_token (JWT ngắn hạn ký bằng app_secret riêng của app, theo đúng
// cơ chế verifyUserToken ở internal/middleware/gateway.go) + refresh_token (chuỗi ngẫu nhiên,
// lưu DB dưới dạng băm SHA-256, có rotation — xem handleRefreshToken ở auth.go).
func issueTokenPair(c *fiber.Ctx, tx pgx.Tx, appSecret, userID string) (accessToken, refreshToken string, aerr *apperrors.AppError) {
	claims := jwt.MapClaims{
		"sub": userID, "app_code": appCode, "iat": time.Now().Unix(), "exp": time.Now().Add(accessTokenTTL).Unix(),
	}
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	accessToken, err := token.SignedString([]byte(appSecret))
	if err != nil {
		return "", "", apperrors.ErrInternal
	}

	refreshToken, err = generateRandomHex(32)
	if err != nil {
		return "", "", apperrors.ErrInternal
	}
	tokenHash := sha256Hex(refreshToken)
	if _, err := tx.Exec(c.Context(),
		`INSERT INTO refresh_tokens (user_id, token_hash, expires_at, user_agent) VALUES ($1,$2,$3,$4)`,
		userID, tokenHash, time.Now().Add(refreshTokenTTL), nullableString(string(c.Request().Header.UserAgent()))); err != nil {
		return "", "", apperrors.ErrInternal
	}
	return accessToken, refreshToken, nil
}
