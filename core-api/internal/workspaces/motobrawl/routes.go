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

	// Đợt 2 (34 API, motobrawl_api_orders_batch2.md + phụ lục 00_PHU_LUC_DATABASE_VA_THAY_DOI.md,
	// theo đúng yêu cầu người dùng 2026-12-05): tài khoản, ví/kho đồ mở rộng, hộp thư, tiến độ
	// map/thống kê, nhiệm vụ, điểm danh, giải đấu, sự kiện. Nối tiếp 13 bảng của đợt 1 ở trên —
	// giữ nguyên cú pháp PostgreSQL đề xuất trong phụ lục, chỉ đổi IF NOT EXISTS/DROP+ADD lại cho
	// idempotent (migration này tự chạy lại ở MỌI lần khởi động server).
	//
	// "admin_audit" (API 45-55 ghi nhật ký quản trị) KHÔNG tạo bảng riêng per-app — tái dùng
	// core.audit_logs sẵn có của toàn nền tảng (internal/admin/auth.go: auditLog), đúng tinh thần
	// "tái dùng cơ chế chung" đã áp dụng cho locked_at ở đầu file này. ADMIN_SET_USER_STATUS cũng
	// không cần endpoint riêng — đã có sẵn LockUser/UnlockUser dùng chung mọi app
	// (internal/admin/data.go), chỉ cần nối nút trên CMS.
	workspaces.RegisterMigration(appCode, `
		ALTER TABLE users ADD COLUMN IF NOT EXISTS deleted_at TIMESTAMPTZ;
		ALTER TABLE inventory ADD COLUMN IF NOT EXISTS source VARCHAR(12) NOT NULL DEFAULT 'buy';
		ALTER TABLE coin_transactions ADD COLUMN IF NOT EXISTS ref VARCHAR(40);
		ALTER TABLE coin_transactions DROP CONSTRAINT IF EXISTS coin_transactions_reason_check;
		ALTER TABLE coin_transactions ADD CONSTRAINT coin_transactions_reason_check
			CHECK (reason IN ('buy','sell','upgrade','race_reward','admin','spend','bonus','task','checkin','tournament','event','mail'));
		ALTER TABLE maps ADD COLUMN IF NOT EXISTS sort_order INT NOT NULL DEFAULT 0;
		ALTER TABLE maps ADD COLUMN IF NOT EXISTS always_open BOOLEAN NOT NULL DEFAULT false;
		-- "purchasable" (yêu cầu người dùng 2026-12-06): phân biệt "hiện trong cửa hàng" (active)
		-- với "mua được bằng xu" — có món (vd vật phẩm sự kiện) cần hiện trong GET_CATALOG để
		-- người chơi biết tới nhưng CHỈ nhận được qua ADMIN_GIVE_ITEM/thư/sự kiện, không qua
		-- BUY_ITEM. Mặc định true để không đổi hành vi các món hiện có.
		ALTER TABLE items ADD COLUMN IF NOT EXISTS purchasable BOOLEAN NOT NULL DEFAULT true;
		ALTER TABLE races ADD COLUMN IF NOT EXISTS tournament_id VARCHAR(24);
		ALTER TABLE races ADD COLUMN IF NOT EXISTS stage INT;
		ALTER TABLE races ADD COLUMN IF NOT EXISTS event_points INT NOT NULL DEFAULT 0;

		-- Sửa lỗi "game phải tự mua 2 món giá 0 trước khi trang bị" nêu ở phụ lục mục 4
		-- (GET_INVENTORY): gp (dash) và suit_stock (suit) đã có sẵn trong danh mục (giá 0) từ
		-- đợt 1 nhưng chưa đánh dấu starter — REGISTER từ nay cấp sẵn cả 2 (chỉ áp dụng tài
		-- khoản đăng ký MỚI; không hồi tố tài khoản cũ).
		UPDATE items SET starter = true WHERE item_code IN ('gp', 'suit_stock') AND starter = false;

		CREATE TABLE IF NOT EXISTS map_progress (
			user_id      UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			map_id       VARCHAR(24) NOT NULL REFERENCES maps(map_id),
			best_rank    INT,
			best_time_ms INT,
			stars        INT NOT NULL DEFAULT 0 CHECK (stars BETWEEN 0 AND 3),
			races        INT NOT NULL DEFAULT 0,
			unlocked     BOOLEAN NOT NULL DEFAULT false,
			updated_at   TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			PRIMARY KEY (user_id, map_id)
		);

		CREATE TABLE IF NOT EXISTS user_stats (
			user_id        UUID PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
			races          INT NOT NULL DEFAULT 0,
			wins           INT NOT NULL DEFAULT 0,
			top3           INT NOT NULL DEFAULT 0,
			kos            INT NOT NULL DEFAULT 0,
			distance_m     BIGINT NOT NULL DEFAULT 0,
			wheelie_s      INT NOT NULL DEFAULT 0,
			police_escapes INT NOT NULL DEFAULT 0,
			crashes        INT NOT NULL DEFAULT 0,
			nitro_uses     INT NOT NULL DEFAULT 0,
			updated_at     TIMESTAMPTZ NOT NULL DEFAULT NOW()
		);

		CREATE TABLE IF NOT EXISTS bonus_limits (
			reason    VARCHAR(16) PRIMARY KEY,
			kind      VARCHAR(8) NOT NULL CHECK (kind IN ('earn','spend')),
			max_each  INT NOT NULL,
			max_daily INT
		);

		CREATE TABLE IF NOT EXISTS bonus_usage (
			user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			reason  VARCHAR(16) NOT NULL REFERENCES bonus_limits(reason),
			day     DATE NOT NULL,
			amount  INT NOT NULL DEFAULT 0,
			PRIMARY KEY (user_id, reason, day)
		);

		CREATE TABLE IF NOT EXISTS mails (
			id         UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			batch_id   UUID,
			user_id    UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			title      VARCHAR(80) NOT NULL,
			body       VARCHAR(500),
			coins      BIGINT NOT NULL DEFAULT 0 CHECK (coins >= 0),
			items      JSONB NOT NULL DEFAULT '[]',
			source     VARCHAR(12) NOT NULL DEFAULT 'admin',
			claimed_at TIMESTAMPTZ,
			expires_at TIMESTAMPTZ NOT NULL,
			created_by VARCHAR(64),
			created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
		);
		CREATE INDEX IF NOT EXISTS idx_mails_user ON mails(user_id, claimed_at, expires_at);

		CREATE TABLE IF NOT EXISTS tasks (
			task_code  VARCHAR(40) PRIMARY KEY,
			type       VARCHAR(12) NOT NULL CHECK (type IN ('daily','weekly','achievement')),
			title      VARCHAR(80) NOT NULL,
			metric     VARCHAR(20) NOT NULL,
			target     INT NOT NULL CHECK (target >= 1),
			map_id     VARCHAR(24) REFERENCES maps(map_id),
			reward     JSONB NOT NULL,
			active     BOOLEAN NOT NULL DEFAULT true,
			sort_order INT NOT NULL DEFAULT 0,
			updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
		);

		CREATE TABLE IF NOT EXISTS user_tasks (
			user_id    UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			task_code  VARCHAR(40) NOT NULL REFERENCES tasks(task_code),
			period     VARCHAR(10) NOT NULL,
			progress   INT NOT NULL DEFAULT 0,
			claimed_at TIMESTAMPTZ,
			updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			PRIMARY KEY (user_id, task_code, period)
		);

		CREATE TABLE IF NOT EXISTS checkin_rewards (
			day   INT PRIMARY KEY CHECK (day BETWEEN 1 AND 7),
			coins INT NOT NULL DEFAULT 0,
			items JSONB NOT NULL DEFAULT '[]'
		);

		CREATE TABLE IF NOT EXISTS checkins (
			user_id  UUID PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
			streak   INT NOT NULL DEFAULT 0,
			last_day DATE
		);

		CREATE TABLE IF NOT EXISTS tournaments (
			tournament_id VARCHAR(24) PRIMARY KEY,
			name          VARCHAR(80) NOT NULL,
			starts_at     TIMESTAMPTZ NOT NULL,
			ends_at       TIMESTAMPTZ NOT NULL,
			entry_fee     INT NOT NULL DEFAULT 0 CHECK (entry_fee >= 0),
			stages        JSONB NOT NULL,
			rewards       JSONB NOT NULL,
			allow_retry   BOOLEAN NOT NULL DEFAULT false,
			active        BOOLEAN NOT NULL DEFAULT true,
			finalized_at  TIMESTAMPTZ,
			created_at    TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			CHECK (ends_at > starts_at)
		);

		CREATE TABLE IF NOT EXISTS tournament_entries (
			tournament_id  VARCHAR(24) NOT NULL REFERENCES tournaments(tournament_id),
			user_id        UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			points         INT NOT NULL DEFAULT 0,
			total_time_ms  BIGINT NOT NULL DEFAULT 0,
			stages_done    INT NOT NULL DEFAULT 0,
			final_rank     INT,
			reward_claimed BOOLEAN NOT NULL DEFAULT false,
			joined_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			PRIMARY KEY (tournament_id, user_id)
		);
		CREATE INDEX IF NOT EXISTS idx_tournament_board ON tournament_entries(tournament_id, points DESC, total_time_ms);

		CREATE TABLE IF NOT EXISTS tournament_results (
			tournament_id VARCHAR(24) NOT NULL,
			user_id       UUID NOT NULL,
			stage         INT NOT NULL,
			rank          INT NOT NULL,
			time_ms       INT NOT NULL,
			points        INT NOT NULL,
			race_id       UUID REFERENCES races(id),
			created_at    TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			PRIMARY KEY (tournament_id, user_id, stage),
			FOREIGN KEY (tournament_id, user_id) REFERENCES tournament_entries(tournament_id, user_id) ON DELETE CASCADE
		);

		CREATE TABLE IF NOT EXISTS events (
			event_id   VARCHAR(24) PRIMARY KEY,
			name       VARCHAR(80) NOT NULL,
			type       VARCHAR(12) NOT NULL CHECK (type IN ('multiplier','discount','points')),
			starts_at  TIMESTAMPTZ NOT NULL,
			ends_at    TIMESTAMPTZ NOT NULL,
			banner     VARCHAR(120),
			effects    JSONB NOT NULL DEFAULT '{}',
			milestones JSONB NOT NULL DEFAULT '[]',
			active     BOOLEAN NOT NULL DEFAULT true,
			CHECK (ends_at > starts_at)
		);

		CREATE TABLE IF NOT EXISTS user_events (
			event_id VARCHAR(24) NOT NULL REFERENCES events(event_id),
			user_id  UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			points   INT NOT NULL DEFAULT 0,
			claimed  JSONB NOT NULL DEFAULT '[]',
			PRIMARY KEY (event_id, user_id)
		);
	`)

	// Đợt 3 (motobrawl_api_orders_batch3.md, yêu cầu người dùng 2026-12-08): SPEND_COINS/
	// CLAIM_BONUS được THAY HẲN (đổi mã lỗi + luật tính, không còn đọc bonus_limits kiểu "trần xu"
	// nữa — xem wallet2.go) và thêm sự kiện "Đăng nhập liên tục 7 ngày" (TOUCH_LOGIN_STREAK/
	// GET_LOGIN_STREAK). login_streaks cùng cấu trúc last_day DATE như bảng checkins sẵn có
	// (checkin.go) để tái dùng đúng cách so sánh "hôm qua/hôm nay" (todayVN()). photo_bonus_claims
	// là bảng MỚI: CLAIM_BONUS reason=photo chỉ thưởng 1 LẦN DUY NHẤT cho mỗi địa danh/tài khoản
	// (không theo ngày như bonus_usage) nên cần khoá riêng theo (user_id, location).
	workspaces.RegisterMigration(appCode, `
		CREATE TABLE IF NOT EXISTS login_streaks (
			user_id     UUID PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
			streak      INT NOT NULL DEFAULT 0,
			last_day    DATE,
			cycles_done INT NOT NULL DEFAULT 0,
			updated_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
		);

		CREATE TABLE IF NOT EXISTS photo_bonus_claims (
			user_id    UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			location   VARCHAR(60) NOT NULL,
			claimed_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			PRIMARY KEY (user_id, location)
		);
	`)

	// Đợt 4 (motobrawl_api_orders_batch4.md, yêu cầu người dùng 2026-12-10): TRACK_EVENTS ghi
	// telemetry do game tự gửi, CHỈ GHI — không đụng ví/kho đồ/bảng xếp hạng (xem telemetry.go).
	// context (platform/device_class/...) được LẶP vào mỗi dòng sự kiện (không tách bảng session
	// riêng) vì ADMIN_TELEMETRY_SUMMARY (telemetryadmin.go) cần lọc theo build/embed_host/
	// device_class trực tiếp trên từng dòng mà không phải JOIN. user_id dùng ON DELETE SET NULL
	// (không CASCADE) vì DELETE_ACCOUNT ở profile.go chỉ ẩn danh hoá — KHÔNG xoá cứng users —
	// nên phải tự UPDATE telemetry_events.user_id = NULL ở đó (xem handleDeleteAccount); SET NULL
	// vẫn cần cho ADMIN_RESET_ALL_DATA (admin.go), nơi users bị xoá cứng thật. Chỉ mục theo đúng
	// mục 2 lưu ý backend của #58: (received_at), (name, received_at), (device_id, session_id),
	// (user_id).
	workspaces.RegisterMigration(appCode, `
		CREATE TABLE IF NOT EXISTS telemetry_events (
			id              BIGSERIAL PRIMARY KEY,
			device_id       VARCHAR(40) NOT NULL,
			session_id      VARCHAR(40) NOT NULL,
			user_id         UUID REFERENCES users(id) ON DELETE SET NULL,
			build           VARCHAR(12) NOT NULL,
			client_event_id VARCHAR(40) NOT NULL,
			name            VARCHAR(20) NOT NULL,
			client_ts       TIMESTAMPTZ NOT NULL,
			seq             INT NOT NULL,
			props           JSONB NOT NULL DEFAULT '{}',
			platform        VARCHAR(10) NOT NULL,
			device_class    VARCHAR(10) NOT NULL,
			os              VARCHAR(20),
			browser         VARCHAR(20),
			screen          VARCHAR(20),
			gpu             VARCHAR(60),
			lang            VARCHAR(5),
			quality         VARCHAR(5),
			embed_host      VARCHAR(60),
			is_guest        BOOLEAN NOT NULL,
			received_at     TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			UNIQUE (device_id, client_event_id)
		);
		CREATE INDEX IF NOT EXISTS idx_telemetry_events_received_at ON telemetry_events(received_at);
		CREATE INDEX IF NOT EXISTS idx_telemetry_events_name_received ON telemetry_events(name, received_at);
		CREATE INDEX IF NOT EXISTS idx_telemetry_events_device_session ON telemetry_events(device_id, session_id);
		CREATE INDEX IF NOT EXISTS idx_telemetry_events_user ON telemetry_events(user_id);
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
