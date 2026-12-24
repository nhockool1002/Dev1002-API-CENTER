// Package gamecongthanh khai báo API cho "Citadel Assault Army Commander" / "Game Công Thành"
// (app_code gamecongthanh) theo đúng gamecongthanh_api_orders.md (batch 1, 14 API), điều chỉnh
// cho khớp convention sẵn có của dev1002-api-center — xem motobrawl (auth/users mở rộng bằng
// ALTER TABLE, khoá tài khoản tái dùng locked_at/locked_by sẵn có của platform) làm mẫu.
package gamecongthanh

import (
	"regexp"
	"time"

	"github.com/gofiber/fiber/v2"

	"dev1002-api-center/core-api/internal/workspaces"
)

const appCode = "gamecongthanh"

const (
	accessTokenTTL         = 1 * time.Hour
	refreshTokenTTL        = 30 * 24 * time.Hour
	newbieShieldMs         = 24 * 60 * 60 * 1000
	maxCityStateBytes      = 256 * 1024
	maxBattleInputBytes    = 16 * 1024
	battleRateLimitPerHour = 30
	identityTokenItem      = "identity_token"

	// --- Batch 2 (PvP) — hằng số từ src/data/pvp.json của repo FE (PVP), KHÔNG admin-editable
	// ở batch này (order doc không yêu cầu).
	pvpLootShare             = 0.2
	pvpCarryPerSoldier       = 40
	pvpTrophyWinBase         = 20
	pvpTrophyWinMin          = 5
	pvpTrophyWinMax          = 40
	pvpTrophyGapDivisor      = 20
	pvpTrophyLoss            = 10
	pvpLoserShieldMs         = 4 * 60 * 60 * 1000
	pvpSameTargetCooldownMs  = 30 * 60 * 1000
	pvpScoutsPerHour         = 10
	pvpAttacksPerHour        = 6
	pvpRivalsShown           = 8
	pvpLeaderboardSize       = 50
	pvpMaxSquadUnits         = battlesimMaxUnits // = battlesim.MaxUnits, tổng quân 1 lần xuất chinh
	anticheatConfigKey       = "put_city_anticheat"
	anticheatFastestTrainSec = 20 // militia, src/data/units.json — cận trên cho phép luyện quân nhanh nhất
)

// battlesimMaxUnits lặp lại battlesim.MaxUnits (const, không import được làm hằng số package
// khác) — xem pvp.go kiểm tra lại bằng battlesim.Validate trước khi mô phỏng thật.
const battlesimMaxUnits = 600

var (
	usernameRegex = regexp.MustCompile(`^[a-zA-Z0-9_]{3,20}$`)
	emailRegex    = regexp.MustCompile(`^[^\s@]+@[^\s@]+\.[^\s@]+$`)
)

// emblemEnum/flagEnum: đúng 8 giá trị của src/data/emblems.json và src/data/colours.json (FE
// repo nhockool1002/Citadel_Assault_Army_Commander_FE) — uniform dùng chung enum với flag.
var (
	emblemEnum = []string{"sun", "moon", "star", "sword", "lotus", "mountain", "wave", "drum"}
	flagEnum   = []string{"crimson", "amber", "jade", "azure", "violet", "moss", "rose", "ivory"}
)

// unitIDs: đúng thứ tự UNIT_IDS của src/data/units.json (repo FE) — dùng để duyệt army.units/
// army.levels trong state JSONB theo thứ tự ổn định (PvP: armySquads, exposedCivilians...).
var unitIDs = []string{"militia", "spearman", "archer", "shield", "cavalry", "siege_tower", "cannon"}

// wallCoverByLevel: cover của src/data/walls.json theo cấp tường (1-4) — tỉ lệ cung thủ công
// thành còn bắn trúng qua tường (càng thấp tường càng tốt).
var wallCoverByLevel = []float64{0.5, 0.42, 0.34, 0.26}

// houseCapacityByLevel/storehouseCapMultiplierByLevel/resourceBaseCap: lặp lại src/data/
// buildings.json (house/storehouse) và src/data/resources.json của repo FE — PHẢI sửa theo nếu
// các file đó đổi (giống cách battlesim/units.json phải khớp src/data/units.json).
var (
	houseCapacityByLevel           = []int{5, 8, 12}
	storehouseCapMultiplierByLevel = []int{2, 4, 8}
	resourceBaseCap                = map[string]int64{"food": 500, "wood": 300, "stone": 300}
)

// buildingMaxCount/buildingMaxLevel: mục C (anti-cheat PUT_CITY, tắt mặc định) — số công trình
// tối đa mỗi loại (buildings.json "max") và cấp tối đa chung cho mọi công trình (3, theo order
// doc batch 2 mục A "Cấp công trình ... vượt mức tối đa (3, 4, 3)").
var buildingMaxCount = map[string]int{"leader_hall": 1, "house": 8, "barracks": 1, "storehouse": 1, "stable": 1, "workshop": 1}

const (
	buildingMaxLevel = 3
	wallMaxLevel     = 4
	unitMaxLevel     = 3
	landMax          = 4
)

func init() {
	// Thứ tự theo FK: users (mở rộng) -> refresh_tokens -> cities -> identities -> wallets ->
	// wallet_grants -> premium_shop_items -> premium_inventory -> camps -> battles.
	workspaces.RegisterMigration(appCode, `
		ALTER TABLE users ADD COLUMN IF NOT EXISTS username VARCHAR(20);
		ALTER TABLE users ADD COLUMN IF NOT EXISTS username_lower VARCHAR(20);
		ALTER TABLE users ADD COLUMN IF NOT EXISTS email_lower VARCHAR(120);
		ALTER TABLE users ALTER COLUMN email TYPE VARCHAR(120);
		ALTER TABLE users ADD COLUMN IF NOT EXISTS password_hash VARCHAR(255);
		ALTER TABLE users ADD COLUMN IF NOT EXISTS display_name VARCHAR(24);
		ALTER TABLE users ADD COLUMN IF NOT EXISTS failed_logins INT NOT NULL DEFAULT 0;
		ALTER TABLE users ADD COLUMN IF NOT EXISTS last_login_at TIMESTAMPTZ;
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

		-- cities: 1 người chơi = đúng 1 thành (PUT_CITY tạo lúc gọi lần đầu, base_revision=0).
		-- state lưu NGUYÊN state.ts GameState client gửi lên, NHƯNG trước khi lưu/trả về luôn bị
		-- ghi đè bởi dữ liệu máy chủ giữ riêng (kimNgan/colours/identityLocked/shieldUntil/
		-- createdAt/grants) — xem city.go applyServerTruth. created_at_ms lưu TÁCH RIÊNG (không
		-- parse lại từ JSONB mỗi lần) để tính shieldUntil = created_at_ms + 24h và giữ nguyên
		-- createdAt gốc qua mọi lần PUT_CITY sau.
		CREATE TABLE IF NOT EXISTS cities (
			user_id       UUID PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
			revision      INT NOT NULL DEFAULT 0,
			state         JSONB NOT NULL,
			created_at_ms BIGINT NOT NULL,
			updated_at    TIMESTAMPTZ NOT NULL DEFAULT NOW()
		);

		-- identities: cờ hiệu/quân phục — tách khỏi cities vì SET_IDENTITY có thể được gọi
		-- trước khi có thành (xem gamecongthanh_api_orders.md #8, không nêu phụ thuộc vào #6/#7).
		-- locked luôn chuyển false->true ở lần gọi đầu tiên và không bao giờ quay lại false.
		CREATE TABLE IF NOT EXISTS identities (
			user_id    UUID PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
			emblem     VARCHAR(16) NOT NULL,
			flag       VARCHAR(16) NOT NULL,
			uniform    VARCHAR(16) NOT NULL,
			locked     BOOLEAN NOT NULL DEFAULT false,
			updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
		);

		CREATE TABLE IF NOT EXISTS wallets (
			user_id    UUID PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
			kim_ngan   BIGINT NOT NULL DEFAULT 0 CHECK (kim_ngan >= 0),
			updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
		);

		-- wallet_grants: quà Kim Ngân (top-up/event/admin) chờ CLAIM_GRANT. status thay cho
		-- claimed_at IS NULL/NOT NULL để CLAIM_GRANT khoá đúng 1 dòng bằng SELECT ... FOR UPDATE
		-- rồi kiểm tra status ngay trong transaction (an toàn khi gọi đồng thời/lặp lại).
		CREATE TABLE IF NOT EXISTS wallet_grants (
			id         UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			user_id    UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			kim_ngan   BIGINT NOT NULL CHECK (kim_ngan > 0),
			reason     VARCHAR(120) NOT NULL,
			source     VARCHAR(12) NOT NULL CHECK (source IN ('topup','event','admin')),
			status     VARCHAR(12) NOT NULL DEFAULT 'pending' CHECK (status IN ('pending','claimed')),
			claimed_at TIMESTAMPTZ,
			created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
		);
		CREATE INDEX IF NOT EXISTS idx_wallet_grants_user ON wallet_grants(user_id, status, created_at);

		-- premium_shop_items: bảng giá cửa hàng Kim Ngân, admin-editable (seed-data), KHÔNG
		-- hardcode trong Go theo đúng yêu cầu Order Format #12.
		CREATE TABLE IF NOT EXISTS premium_shop_items (
			item       VARCHAR(40) PRIMARY KEY,
			price      BIGINT NOT NULL CHECK (price >= 0),
			active     BOOLEAN NOT NULL DEFAULT true,
			updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
		);

		CREATE TABLE IF NOT EXISTS premium_inventory (
			user_id    UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			item       VARCHAR(40) NOT NULL,
			qty        INT NOT NULL DEFAULT 0 CHECK (qty >= 0),
			updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			PRIMARY KEY (user_id, item)
		);

		-- camps: danh sách trại bot toàn cục, admin-editable (seed-data) — field name camelCase
		-- (march_sec/gate_hp/respawn_min cột SQL -> marchSec/gateHp/respawnMin JSON ở GET_CAMPS)
		-- khớp đúng camps.json của FE repo (game đọc trực tiếp, không đổi tên).
		CREATE TABLE IF NOT EXISTS camps (
			id          VARCHAR(40) PRIMARY KEY,
			name        VARCHAR(80) NOT NULL,
			level       INT NOT NULL,
			march_sec   INT NOT NULL,
			army        JSONB NOT NULL,
			gate_hp     INT NOT NULL,
			cover       NUMERIC(4,2) NOT NULL,
			loot        JSONB NOT NULL,
			respawn_min INT NOT NULL,
			sort_order  INT NOT NULL DEFAULT 0,
			active      BOOLEAN NOT NULL DEFAULT true
		);

		-- battles: lưu NGUYÊN input/kết quả client báo lên, kèm phán quyết của máy chủ
		-- (các cột accepted/server_* thêm bên dưới).
		CREATE TABLE IF NOT EXISTS battles (
			id         UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			user_id    UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			kind       VARCHAR(10) NOT NULL CHECK (kind IN ('raid','assault')),
			input      JSONB NOT NULL,
			winner     VARCHAR(10) NOT NULL CHECK (winner IN ('defender','attacker')),
			ticks      INT NOT NULL CHECK (ticks BETWEEN 1 AND 240),
			camp_id    VARCHAR(40) REFERENCES camps(id),
			created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
		);
		CREATE INDEX IF NOT EXISTS idx_battles_user_created ON battles(user_id, created_at DESC);

		-- Phán quyết của máy chủ sau khi tự chạy lại mô phỏng (battlesim). NULL = trận lưu trước
		-- khi có thẩm định. accepted=false nghĩa là kết quả client báo KHÔNG khớp bản máy chủ.
		ALTER TABLE battles ADD COLUMN IF NOT EXISTS accepted BOOLEAN;
		ALTER TABLE battles ADD COLUMN IF NOT EXISTS server_winner VARCHAR(10);
		ALTER TABLE battles ADD COLUMN IF NOT EXISTS server_ticks INT;

		-- Batch 2 (PvP). trophies/shield_until_ms/power trở thành cột riêng server giữ (như
		-- wallets.kim_ngan) thay vì suy ra lại mỗi lần: ATTACK_PLAYER phải SỬA khiên (kết thúc
		-- sớm cho người đánh, cấp 4h cho người thua) chứ không còn là hằng số created_at_ms+24h;
		-- power dùng để LIST_RIVALS tìm nhanh người có lực lượng gần nhau bằng SQL (ORDER BY
		-- abs(power-x)) thay vì phải parse state JSONB của mọi người chơi. Thành đã tồn tại từ
		-- batch 1 được backfill shield_until_ms = created_at_ms + 24h (giữ nguyên hành vi cũ)
		-- trước khi ép NOT NULL.
		ALTER TABLE cities ADD COLUMN IF NOT EXISTS trophies BIGINT NOT NULL DEFAULT 0;
		ALTER TABLE cities ADD COLUMN IF NOT EXISTS shield_until_ms BIGINT;
		ALTER TABLE cities ADD COLUMN IF NOT EXISTS power BIGINT NOT NULL DEFAULT 0;
		ALTER TABLE cities ADD COLUMN IF NOT EXISTS trophies_updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW();
		UPDATE cities SET shield_until_ms = created_at_ms + 86400000 WHERE shield_until_ms IS NULL;
		ALTER TABLE cities ALTER COLUMN shield_until_ms SET NOT NULL;
		CREATE INDEX IF NOT EXISTS idx_cities_power ON cities(power);
		CREATE INDEX IF NOT EXISTS idx_cities_trophies_rank ON cities(trophies DESC, trophies_updated_at ASC);

		-- pvp_reports: một dòng cho MỖI BÊN của một trận PvP (role attack/defence). Vừa là
		-- nhật ký trả về GET_RANKING.reports, vừa dùng đếm giới hạn 6 trận/giờ và khoá 30 phút/
		-- mục tiêu của CHÍNH người đánh (role='attack').
		CREATE TABLE IF NOT EXISTS pvp_reports (
			id             UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			user_id        UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			rival_id       UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			role           VARCHAR(10) NOT NULL CHECK (role IN ('attack','defence')),
			rival_name     VARCHAR(24) NOT NULL,
			won            BOOLEAN NOT NULL,
			lost           JSONB NOT NULL,
			enemy_killed   INT NOT NULL,
			enemy_total    INT NOT NULL,
			loot           JSONB NOT NULL,
			trophies_delta INT NOT NULL,
			created_at     TIMESTAMPTZ NOT NULL DEFAULT NOW()
		);
		CREATE INDEX IF NOT EXISTS idx_pvp_reports_user_created ON pvp_reports(user_id, created_at DESC);
		CREATE INDEX IF NOT EXISTS idx_pvp_reports_attack_cooldown ON pvp_reports(user_id, rival_id, created_at DESC) WHERE role = 'attack';

		-- pvp_scout_log: chỉ dùng đếm giới hạn 10 lần do thám/giờ/người chơi.
		CREATE TABLE IF NOT EXISTS pvp_scout_log (
			id         UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			user_id    UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			target_id  UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
		);
		CREATE INDEX IF NOT EXISTS idx_pvp_scout_log_user_created ON pvp_scout_log(user_id, created_at DESC);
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

func objectField(body map[string]interface{}, key string) (map[string]interface{}, bool) {
	m, ok := body[key].(map[string]interface{})
	return m, ok
}

func nullableString(s string) interface{} {
	if s == "" {
		return nil
	}
	return s
}
