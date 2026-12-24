// Package stampaapp khai báo toàn bộ API cho Stampa — Your E-Passport Memories, theo đúng
// "Stampa — Bộ yêu cầu API (Order Format) đầy đủ" (stampaapp_api_orders_full.md, 67 API,
// 2026-12-13). Quy ước:
//
//   - `users` nền tảng (app_template) được MỞ RỘNG bằng ALTER TABLE (như mọi app khác), không
//     tạo bảng users riêng.
//   - Idempotency ghi dữ liệu dùng đúng pattern cột `*_id`/`client_*_id` + UNIQUE index đã thấy ở
//     motobrawl (races.idempotency_key, coin_transactions.idempotency_key) — client sinh UUID,
//     server UNIQUE-constraint + bắt lỗi qua workspaces.IsUniqueViolation.
//   - Quyền riêng tư vị trí (mục "Quyền riêng tư vị trí" của order doc): toạ độ GPS gốc CHỈ chủ
//     chuyến xem được qua các API chính chủ (GET_TRIP_DETAIL khi is_mine, SYNC_TRIP_POINTS...);
//     mọi API trả dữ liệu cho người khác (GET_MAP_OVERVIEW, GET_TRIP_DETAIL khi viewer!=owner,
//     GET_PLACE_DETAIL...) phải đi qua bước "redact" (xem privacy.go) trước khi trả về.
//   - home_zone_lat/lng của user_settings được đánh dấu RegisterSensitiveColumn (ẩn trên Admin
//     Data Browser) — không mã hoá ứng dụng riêng vì package workspaces không có Encryptor dùng
//     chung (khác Storage ở storageaccess.go); xem ghi chú trong migration bên dưới.
//   - 2 webhook store (STORE_WEBHOOK_APPLE/GOOGLE, GĐ2) đòi hỏi xác thực KHÔNG qua App Sign
//     (JWS của Apple / OIDC token của Google Pub/Sub) — WorkspaceGuard (gateway.go) hiện yêu cầu
//     X-App-ID ở MỌI request không ngoại lệ, nên 2 endpoint này cần một thay đổi ở tầng middleware
//     dùng chung (ngoài phạm vi 1 workspace package) — CHƯA đăng ký trong RegisterEndpoint, xem
//     pro.go để biết lý do đầy đủ và các bảng đã được tạo sẵn (pro_webhook_events) chờ dùng.
package stampaapp

import (
	"regexp"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/golang-jwt/jwt/v5"
	"github.com/jackc/pgx/v5"

	apperrors "dev1002-api-center/core-api/internal/errors"
	"dev1002-api-center/core-api/internal/workspaces"
)

const appCode = "stampaapp"

const (
	accessTokenTTL  = 1 * time.Hour
	refreshTokenTTL = 30 * 24 * time.Hour
)

var (
	usernameRegex = regexp.MustCompile(`^[a-z0-9._]{3,30}$`)
	emailRegex    = regexp.MustCompile(`^[^\s@]+@[^\s@]+\.[^\s@]+$`)
	isoCountryRe  = regexp.MustCompile(`^[A-Z]{2}$`)
)

var validFrames = map[string]bool{"C": true, "R": true, "O": true, "G": true}

func init() {
	// --- Đợt 1: Tài khoản, Auth, Hồ sơ, Theo dõi, Cài đặt, Thiết bị ---
	workspaces.RegisterMigration(appCode, `
		ALTER TABLE users ADD COLUMN IF NOT EXISTS username VARCHAR(30);
		ALTER TABLE users ADD COLUMN IF NOT EXISTS username_lower VARCHAR(30);
		ALTER TABLE users ADD COLUMN IF NOT EXISTS email_lower VARCHAR(254);
		ALTER TABLE users ALTER COLUMN email TYPE VARCHAR(254);
		ALTER TABLE users ADD COLUMN IF NOT EXISTS display_name VARCHAR(50);
		ALTER TABLE users ADD COLUMN IF NOT EXISTS bio VARCHAR(160);
		ALTER TABLE users ADD COLUMN IF NOT EXISTS avatar_media_id UUID;
		ALTER TABLE users ADD COLUMN IF NOT EXISTS home_country VARCHAR(5);
		ALTER TABLE users ADD COLUMN IF NOT EXISTS auth_providers JSONB NOT NULL DEFAULT '[]';
		ALTER TABLE users ADD COLUMN IF NOT EXISTS is_pro BOOLEAN NOT NULL DEFAULT false;
		ALTER TABLE users ADD COLUMN IF NOT EXISTS status VARCHAR(20) NOT NULL DEFAULT 'active';
		ALTER TABLE users ADD COLUMN IF NOT EXISTS delete_after TIMESTAMPTZ;
		ALTER TABLE users ADD COLUMN IF NOT EXISTS delete_reason VARCHAR(300);
		ALTER TABLE users ADD COLUMN IF NOT EXISTS followers_count INT NOT NULL DEFAULT 0;
		ALTER TABLE users ADD COLUMN IF NOT EXISTS following_count INT NOT NULL DEFAULT 0;
		ALTER TABLE users ADD COLUMN IF NOT EXISTS password_hash VARCHAR(255);
		ALTER TABLE users DROP CONSTRAINT IF EXISTS users_status_check;
		ALTER TABLE users ADD CONSTRAINT users_status_check CHECK (status IN ('active','pending_delete'));
		CREATE UNIQUE INDEX IF NOT EXISTS users_username_lower_key ON users (username_lower) WHERE username_lower IS NOT NULL;
		CREATE UNIQUE INDEX IF NOT EXISTS users_email_lower_key ON users (email_lower) WHERE email_lower IS NOT NULL;

		-- devices (đã có sẵn từ app_template: id,user_id,device_id,platform,app_version,
		-- last_seen_at,created_at) mở rộng thêm push token + ngôn ngữ/múi giờ cho
		-- REGISTER_PUSH_TOKEN, thay vì tạo bảng push_tokens riêng.
		ALTER TABLE devices ADD COLUMN IF NOT EXISTS push_token VARCHAR(512);
		ALTER TABLE devices ADD COLUMN IF NOT EXISTS locale VARCHAR(5);
		ALTER TABLE devices ADD COLUMN IF NOT EXISTS timezone VARCHAR(64);
		CREATE UNIQUE INDEX IF NOT EXISTS devices_user_device_key ON devices (user_id, device_id);

		CREATE TABLE IF NOT EXISTS auth_identities (
			id           UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			user_id      UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			provider     VARCHAR(10) NOT NULL CHECK (provider IN ('apple','google','email','password')),
			provider_uid VARCHAR(255) NOT NULL,
			email        VARCHAR(254),
			apple_refresh_token VARCHAR(2000),
			created_at   TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			UNIQUE (provider, provider_uid)
		);
		CREATE INDEX IF NOT EXISTS idx_auth_identities_user ON auth_identities(user_id);
		-- Bảng có thể đã tồn tại từ trước với CHECK cũ chỉ cho apple/google/email — nới thêm
		-- 'password' cho AUTH_REGISTER/AUTH_LOGIN_PASSWORD (issue stamppaapp#4, comment đăng ký
		-- tài khoản thường). CREATE TABLE IF NOT EXISTS ở trên không tự sửa CHECK của bảng cũ.
		ALTER TABLE auth_identities DROP CONSTRAINT IF EXISTS auth_identities_provider_check;
		ALTER TABLE auth_identities ADD CONSTRAINT auth_identities_provider_check CHECK (provider IN ('apple','google','email','password'));

		CREATE TABLE IF NOT EXISTS otp_requests (
			id         BIGSERIAL PRIMARY KEY,
			email      VARCHAR(254) NOT NULL,
			code_hash  CHAR(64) NOT NULL,
			attempts   INT NOT NULL DEFAULT 0,
			expires_at TIMESTAMPTZ NOT NULL,
			used_at    TIMESTAMPTZ,
			created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
		);
		CREATE INDEX IF NOT EXISTS idx_otp_requests_email ON otp_requests(email, created_at DESC);

		CREATE TABLE IF NOT EXISTS refresh_tokens (
			id         UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			user_id    UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			device_id  VARCHAR(64) NOT NULL,
			token_hash CHAR(64) NOT NULL UNIQUE,
			revoked_at TIMESTAMPTZ,
			expires_at TIMESTAMPTZ NOT NULL,
			created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
		);
		CREATE INDEX IF NOT EXISTS idx_refresh_tokens_user ON refresh_tokens(user_id);
		CREATE INDEX IF NOT EXISTS idx_refresh_tokens_device ON refresh_tokens(user_id, device_id);

		CREATE TABLE IF NOT EXISTS data_exports (
			id           UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			user_id      UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			format       VARCHAR(10) NOT NULL DEFAULT 'zip_json',
			status       VARCHAR(12) NOT NULL DEFAULT 'queued' CHECK (status IN ('queued','processing','ready','expired','failed')),
			storage_key  VARCHAR(255),
			size_bytes   BIGINT,
			requested_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			ready_at     TIMESTAMPTZ,
			expires_at   TIMESTAMPTZ
		);
		CREATE INDEX IF NOT EXISTS idx_data_exports_user ON data_exports(user_id, requested_at DESC);

		CREATE TABLE IF NOT EXISTS guest_import_claims (
			user_id    UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			kind       VARCHAR(10) NOT NULL CHECK (kind IN ('stamp','trip','checkin','wishlist')),
			client_id  VARCHAR(64) NOT NULL,
			created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			PRIMARY KEY (user_id, kind, client_id)
		);

		CREATE TABLE IF NOT EXISTS follows (
			follower_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			followee_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			PRIMARY KEY (follower_id, followee_id)
		);
		CREATE INDEX IF NOT EXISTS idx_follows_followee ON follows(followee_id);

		CREATE TABLE IF NOT EXISTS blocks (
			blocker_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			blocked_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			PRIMARY KEY (blocker_id, blocked_id)
		);
		CREATE INDEX IF NOT EXISTS idx_blocks_blocked ON blocks(blocked_id);

		CREATE TABLE IF NOT EXISTS reports (
			id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			reporter_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			target_type VARCHAR(10) NOT NULL CHECK (target_type IN ('trip','photo','comment','user')),
			target_id   VARCHAR(64) NOT NULL,
			reason      VARCHAR(16) NOT NULL CHECK (reason IN ('spam','inappropriate','harassment','privacy','other')),
			detail      VARCHAR(500),
			status      VARCHAR(12) NOT NULL DEFAULT 'received',
			created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			UNIQUE (reporter_id, target_type, target_id)
		);
		CREATE INDEX IF NOT EXISTS idx_reports_target ON reports(target_type, target_id);

		-- home_zone_lat/lng: toạ độ "vùng nhà" — nhạy cảm, chỉ owner (GET/UPDATE_SETTINGS) đọc
		-- được; đánh dấu RegisterSensitiveColumn bên dưới để Admin Data Browser che giá trị.
		CREATE TABLE IF NOT EXISTS user_settings (
			user_id                  UUID PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
			home_zone_enabled        BOOLEAN NOT NULL DEFAULT false,
			home_zone_lat            DOUBLE PRECISION,
			home_zone_lng            DOUBLE PRECISION,
			home_zone_radius_m       INT NOT NULL DEFAULT 1000 CHECK (home_zone_radius_m IN (500,1000,1500,2000)),
			publish_delay_hours      INT NOT NULL DEFAULT 0 CHECK (publish_delay_hours IN (0,6,24,72)),
			strip_exif_on_public     BOOLEAN NOT NULL DEFAULT true,
			default_trip_visibility  VARCHAR(10) NOT NULL DEFAULT 'private' CHECK (default_trip_visibility IN ('private','friends','public')),
			profile_visibility       VARCHAR(10) NOT NULL DEFAULT 'public' CHECK (profile_visibility IN ('public','followers')),
			theme                    VARCHAR(10) NOT NULL DEFAULT 'system',
			language                 VARCHAR(5) NOT NULL DEFAULT 'vi',
			stamp_sound              BOOLEAN NOT NULL DEFAULT true,
			haptic                   BOOLEAN NOT NULL DEFAULT true,
			reduce_motion            BOOLEAN NOT NULL DEFAULT false,
			notif_likes              BOOLEAN NOT NULL DEFAULT true,
			notif_comments           BOOLEAN NOT NULL DEFAULT true,
			notif_new_followers      BOOLEAN NOT NULL DEFAULT true,
			notif_milestones         BOOLEAN NOT NULL DEFAULT true,
			updated_at               TIMESTAMPTZ NOT NULL DEFAULT NOW()
		);
	`)

	workspaces.RegisterSensitiveColumn(appCode, "user_settings", "home_zone_lat")
	workspaces.RegisterSensitiveColumn(appCode, "user_settings", "home_zone_lng")

	// --- Đợt 2: Danh mục địa lý/con dấu (import bởi cmd/stampa_import_catalog) ---
	workspaces.RegisterMigration(appCode, `
		CREATE TABLE IF NOT EXISTS regions_catalog (
			code            VARCHAR(10) PRIMARY KEY,
			continent_code  VARCHAR(10) NOT NULL,
			continent_name  VARCHAR(60) NOT NULL,
			name            VARCHAR(60) NOT NULL,
			map_color       VARCHAR(7),
			ink_primary     VARCHAR(7),
			ink_alt         VARCHAR(7),
			ink_dark        VARCHAR(7)
		);

		CREATE TABLE IF NOT EXISTS countries_catalog (
			iso                 VARCHAR(5) PRIMARY KEY,
			name                VARCHAR(100) NOT NULL,
			native              VARCHAR(100),
			region_code         VARCHAR(10) REFERENCES regions_catalog(code),
			slug                VARCHAR(40) NOT NULL,
			icon                VARCHAR(40),
			landmark_vi         VARCHAR(160),
			landmark_en         VARCHAR(160),
			microcopy_vi        VARCHAR(400),
			microcopy_en        VARCHAR(400),
			recommended_frame   CHAR(1) NOT NULL DEFAULT 'C' CHECK (recommended_frame IN ('C','R','O','G')),
			destinations_count  INT NOT NULL DEFAULT 0,
			has_extreme_points  BOOLEAN NOT NULL DEFAULT false
		);

		-- slug CHỈ duy nhất TRONG PHẠM VI 1 quốc gia (vd. "central"/"western"/"northern" lặp lại
		-- ở hàng chục nước) — manifest.json gốc có 70 slug trùng nhau giữa các nước khác nhau,
		-- nên khoá chính PHẢI là (country, slug), không phải slug một mình. Mọi bảng tham chiếu
		-- tới 1 điểm đến đều phải mang theo cả destination_slug LẪN country.
		CREATE TABLE IF NOT EXISTS destinations_catalog (
			slug              VARCHAR(80) NOT NULL,
			country           VARCHAR(5) NOT NULL REFERENCES countries_catalog(iso),
			region_code       VARCHAR(10) NOT NULL REFERENCES regions_catalog(code),
			name              VARCHAR(100) NOT NULL,
			native            VARCHAR(100),
			vn_region         VARCHAR(10),
			is_country        BOOLEAN NOT NULL DEFAULT false,
			recommended_frame CHAR(1) NOT NULL DEFAULT 'C' CHECK (recommended_frame IN ('C','R','O','G')),
			frame_reason      VARCHAR(80),
			icon              VARCHAR(40),
			landmark_vi       VARCHAR(160),
			landmark_en       VARCHAR(160),
			microcopy_vi      VARCHAR(400),
			microcopy_en      VARCHAR(400),
			centroid_lat      DOUBLE PRECISION,
			centroid_lng      DOUBLE PRECISION,
			bbox_radius_km    DOUBLE PRECISION,
			PRIMARY KEY (country, slug)
		);
		CREATE INDEX IF NOT EXISTS idx_destinations_country ON destinations_catalog(country);
		CREATE INDEX IF NOT EXISTS idx_destinations_region ON destinations_catalog(region_code);

		CREATE TABLE IF NOT EXISTS destination_stamp_files (
			country          VARCHAR(5) NOT NULL,
			destination_slug VARCHAR(80) NOT NULL,
			frame            CHAR(1) NOT NULL CHECK (frame IN ('C','R','O','G')),
			variant          VARCHAR(10) NOT NULL CHECK (variant IN ('primary','alt','dark','unvisited')),
			storage_key      VARCHAR(255) NOT NULL,
			PRIMARY KEY (country, destination_slug, frame, variant),
			FOREIGN KEY (country, destination_slug) REFERENCES destinations_catalog(country, slug) ON DELETE CASCADE
		);

		CREATE TABLE IF NOT EXISTS vn_regions_catalog (
			code      VARCHAR(10) PRIMARY KEY,
			name      VARCHAR(60) NOT NULL,
			map_color VARCHAR(7)
		);

		CREATE TABLE IF NOT EXISTS place_types_catalog (
			code    VARCHAR(20) PRIMARY KEY,
			name_vi VARCHAR(60) NOT NULL,
			name_en VARCHAR(60) NOT NULL,
			icon    VARCHAR(40),
			color   VARCHAR(7)
		);

		CREATE TABLE IF NOT EXISTS places_catalog (
			place_id         VARCHAR(60) PRIMARY KEY,
			destination_slug VARCHAR(80),
			country          VARCHAR(5) NOT NULL,
			name             VARCHAR(120) NOT NULL,
			type_code        VARCHAR(20) REFERENCES place_types_catalog(code),
			summary          VARCHAR(500),
			lat              DOUBLE PRECISION,
			lng              DOUBLE PRECISION,
			elevation_m      INT,
			photo_url        VARCHAR(255),
			FOREIGN KEY (country, destination_slug) REFERENCES destinations_catalog(country, slug)
		);
		CREATE INDEX IF NOT EXISTS idx_places_destination ON places_catalog(country, destination_slug);
		CREATE INDEX IF NOT EXISTS idx_places_type ON places_catalog(type_code);

		CREATE TABLE IF NOT EXISTS destination_guides (
			country           VARCHAR(5) NOT NULL,
			destination_slug  VARCHAR(80) NOT NULL,
			duration          VARCHAR(5) NOT NULL CHECK (duration IN ('2d','3-4d','5d+')),
			itinerary         JSONB NOT NULL DEFAULT '[]',
			faq               JSONB NOT NULL DEFAULT '[]',
			hero_url          VARCHAR(255),
			region_name       VARCHAR(80),
			best_season_months JSONB,
			best_season_text  VARCHAR(300),
			PRIMARY KEY (country, destination_slug, duration),
			FOREIGN KEY (country, destination_slug) REFERENCES destinations_catalog(country, slug) ON DELETE CASCADE
		);

		CREATE TABLE IF NOT EXISTS extreme_points (
			country       VARCHAR(5) NOT NULL,
			code          VARCHAR(10) NOT NULL,
			name          VARCHAR(80) NOT NULL,
			province_slug VARCHAR(80),
			lat           DOUBLE PRECISION NOT NULL,
			lng           DOUBLE PRECISION NOT NULL,
			PRIMARY KEY (country, code)
		);

		-- Chưa có nguồn dữ liệu đa giác ranh giới hành chính thật (Stampa_Stamps_World.zip chỉ
		-- có hình nghệ thuật con dấu + manifest, KHÔNG có hình học biên giới) — bảng này sẵn
		-- sàng dùng khi có nguồn geometry thật; tạm thời download_url có thể NULL (xem catalog.go
		-- GET_BOUNDARY_PACK trả STAMPA_BOUNDARY_NOT_AVAILABLE khi chưa có gói cho quốc gia đó).
		CREATE TABLE IF NOT EXISTS boundary_packs (
			country             VARCHAR(10) PRIMARY KEY,
			boundaries_version  VARCHAR(20) NOT NULL,
			format              VARCHAR(20) NOT NULL DEFAULT 'geojson.gz',
			storage_key         VARCHAR(255),
			size_bytes          BIGINT,
			sha256              CHAR(64),
			destinations_count  INT,
			tolerance_m         INT,
			updated_at          TIMESTAMPTZ NOT NULL DEFAULT NOW()
		);
	`)

	// --- Đợt 3: Hộ chiếu/Con dấu, Hành trình/GPS, Check-in ---
	workspaces.RegisterMigration(appCode, `
		-- UNIQUE (user_id, destination_slug, country) chứ không phải (user_id, destination_slug)
		-- một mình — slug chỉ duy nhất trong phạm vi 1 quốc gia (xem ghi chú ở destinations_catalog).
		CREATE TABLE IF NOT EXISTS passport_stamps (
			id               UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			user_id          UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			destination_slug VARCHAR(80) NOT NULL,
			country          VARCHAR(5) NOT NULL,
			stamped_at       TIMESTAMPTZ NOT NULL,
			method           VARCHAR(16) NOT NULL CHECK (method IN ('gps_auto','manual_checkin','photo_import','guest_import')),
			frame            CHAR(1) NOT NULL DEFAULT 'C' CHECK (frame IN ('C','R','O','G')),
			cover_photo_id   UUID,
			trip_id          UUID,
			client_claim_id  VARCHAR(64),
			lat              DOUBLE PRECISION,
			lng              DOUBLE PRECISION,
			created_at       TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			UNIQUE (user_id, destination_slug, country),
			FOREIGN KEY (country, destination_slug) REFERENCES destinations_catalog(country, slug)
		);
		CREATE INDEX IF NOT EXISTS idx_passport_stamps_user ON passport_stamps(user_id, stamped_at DESC);
		CREATE UNIQUE INDEX IF NOT EXISTS uq_passport_stamps_claim ON passport_stamps(user_id, client_claim_id) WHERE client_claim_id IS NOT NULL;
		-- Nới CHECK method thêm 'past_visit' (issue stamppaapp#4 mục 13) — bảng có thể đã tồn
		-- tại từ trước với CHECK cũ, CREATE TABLE IF NOT EXISTS ở trên không tự sửa nó.
		ALTER TABLE passport_stamps DROP CONSTRAINT IF EXISTS passport_stamps_method_check;
		ALTER TABLE passport_stamps ADD CONSTRAINT passport_stamps_method_check CHECK (method IN ('gps_auto','manual_checkin','photo_import','guest_import','past_visit'));

		CREATE TABLE IF NOT EXISTS trips (
			id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			user_id         UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			client_trip_id  VARCHAR(64) NOT NULL,
			title           VARCHAR(80),
			description     VARCHAR(2000),
			visibility      VARCHAR(10) NOT NULL DEFAULT 'private' CHECK (visibility IN ('private','friends','public')),
			status          VARCHAR(10) NOT NULL DEFAULT 'recording' CHECK (status IN ('recording','paused','finished')),
			transport       VARCHAR(12),
			started_at      TIMESTAMPTZ NOT NULL,
			ended_at        TIMESTAMPTZ,
			timezone        VARCHAR(64),
			distance_m      BIGINT NOT NULL DEFAULT 0,
			moving_seconds  BIGINT NOT NULL DEFAULT 0,
			max_alt_m       INT,
			cover_photo_id  UUID,
			last_seq        INT NOT NULL DEFAULT -1,
			publish_at      TIMESTAMPTZ,
			route_z6        JSONB,
			route_z10       JSONB,
			route_z14       JSONB,
			route_preview   JSONB,
			likes_count     INT NOT NULL DEFAULT 0,
			comments_count  INT NOT NULL DEFAULT 0,
			hidden_at       TIMESTAMPTZ,
			deleted_at      TIMESTAMPTZ,
			created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			updated_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			UNIQUE (user_id, client_trip_id)
		);
		CREATE INDEX IF NOT EXISTS idx_trips_user ON trips(user_id, started_at DESC);
		CREATE INDEX IF NOT EXISTS idx_trips_visibility_publish ON trips(visibility, publish_at);

		CREATE TABLE IF NOT EXISTS trip_points (
			trip_id           UUID NOT NULL REFERENCES trips(id) ON DELETE CASCADE,
			seq               INT NOT NULL,
			idx               INT NOT NULL,
			t                 BIGINT NOT NULL,
			lat               DOUBLE PRECISION NOT NULL,
			lng               DOUBLE PRECISION NOT NULL,
			alt_m             DOUBLE PRECISION,
			acc_m             DOUBLE PRECISION,
			speed_mps         DOUBLE PRECISION,
			is_paused_segment BOOLEAN NOT NULL DEFAULT false,
			PRIMARY KEY (trip_id, seq, idx)
		);
		CREATE INDEX IF NOT EXISTS idx_trip_points_trip_t ON trip_points(trip_id, t);

		CREATE TABLE IF NOT EXISTS trip_checkins (
			id                 UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			user_id            UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			client_checkin_id  VARCHAR(64) NOT NULL,
			trip_id            UUID REFERENCES trips(id) ON DELETE SET NULL,
			place_id           VARCHAR(60) REFERENCES places_catalog(place_id),
			lat                DOUBLE PRECISION NOT NULL,
			lng                DOUBLE PRECISION NOT NULL,
			accuracy_m         DOUBLE PRECISION,
			at                 TIMESTAMPTZ NOT NULL,
			note               VARCHAR(280),
			created_at         TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			UNIQUE (user_id, client_checkin_id)
		);
		CREATE INDEX IF NOT EXISTS idx_trip_checkins_user ON trip_checkins(user_id, at DESC);
		CREATE INDEX IF NOT EXISTS idx_trip_checkins_place ON trip_checkins(place_id);

		CREATE TABLE IF NOT EXISTS badges (
			code     VARCHAR(40) PRIMARY KEY,
			name     VARCHAR(80) NOT NULL,
			target   INT NOT NULL DEFAULT 1,
			icon_url VARCHAR(255)
		);
		CREATE TABLE IF NOT EXISTS user_badges (
			user_id     UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			badge_code  VARCHAR(40) NOT NULL REFERENCES badges(code),
			progress    INT NOT NULL DEFAULT 0,
			unlocked_at TIMESTAMPTZ,
			PRIMARY KEY (user_id, badge_code)
		);
	`)

	// --- Đợt 4: Media/Ảnh, Wishlist, Cộng đồng/Thông báo, Pro (GĐ2, chỉ tạo bảng) ---
	workspaces.RegisterMigration(appCode, `
		CREATE TABLE IF NOT EXISTS media (
			id                 UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			owner_user_id      UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			purpose            VARCHAR(12) NOT NULL CHECK (purpose IN ('trip_photo','avatar')),
			content_type       VARCHAR(32) NOT NULL,
			size_bytes         BIGINT NOT NULL,
			sha256             CHAR(64),
			status             VARCHAR(10) NOT NULL DEFAULT 'pending' CHECK (status IN ('pending','uploaded','failed')),
			storage_key        VARCHAR(255) NOT NULL,
			thumb_keys         JSONB,
			exif_stripped_key  VARCHAR(255),
			presign_expires_at TIMESTAMPTZ,
			created_at         TIMESTAMPTZ NOT NULL DEFAULT NOW()
		);
		CREATE INDEX IF NOT EXISTS idx_media_owner ON media(owner_user_id);

		CREATE TABLE IF NOT EXISTS trip_photos (
			id         UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			trip_id    UUID NOT NULL REFERENCES trips(id) ON DELETE CASCADE,
			media_id   UUID NOT NULL REFERENCES media(id),
			taken_at   TIMESTAMPTZ NOT NULL,
			lat        DOUBLE PRECISION,
			lng        DOUBLE PRECISION,
			located_by VARCHAR(12) CHECK (located_by IN ('device_gps','exif','nearest_track','none')),
			caption    VARCHAR(200),
			day_index  INT,
			created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
		);
		CREATE INDEX IF NOT EXISTS idx_trip_photos_trip ON trip_photos(trip_id);

		CREATE TABLE IF NOT EXISTS trip_import_drafts (
			id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			user_id     UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			photos_meta JSONB NOT NULL,
			preview     JSONB NOT NULL,
			created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			expires_at  TIMESTAMPTZ NOT NULL
		);

		CREATE TABLE IF NOT EXISTS wishlist (
			user_id     UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			target_type VARCHAR(12) NOT NULL CHECK (target_type IN ('place','destination')),
			target_id   VARCHAR(80) NOT NULL,
			country     VARCHAR(5),
			created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			PRIMARY KEY (user_id, target_type, target_id)
		);

		CREATE TABLE IF NOT EXISTS trip_likes (
			trip_id    UUID NOT NULL REFERENCES trips(id) ON DELETE CASCADE,
			user_id    UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			PRIMARY KEY (trip_id, user_id)
		);

		CREATE TABLE IF NOT EXISTS trip_comments (
			id                UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			trip_id           UUID NOT NULL REFERENCES trips(id) ON DELETE CASCADE,
			author_user_id    UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			text              VARCHAR(500) NOT NULL,
			client_comment_id VARCHAR(64) NOT NULL,
			hidden_at         TIMESTAMPTZ,
			deleted_at        TIMESTAMPTZ,
			created_at        TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			UNIQUE (author_user_id, client_comment_id)
		);
		CREATE INDEX IF NOT EXISTS idx_trip_comments_trip ON trip_comments(trip_id, created_at);

		CREATE TABLE IF NOT EXISTS notifications (
			id                UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			recipient_user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			type              VARCHAR(16) NOT NULL CHECK (type IN ('like','comment','follow','milestone','stamp_reminder','system')),
			actor_user_id     UUID REFERENCES users(id) ON DELETE SET NULL,
			target_type       VARCHAR(16),
			target_id         VARCHAR(64),
			text              VARCHAR(300),
			read_at           TIMESTAMPTZ,
			created_at        TIMESTAMPTZ NOT NULL DEFAULT NOW()
		);
		CREATE INDEX IF NOT EXISTS idx_notifications_recipient ON notifications(recipient_user_id, created_at DESC);
		CREATE INDEX IF NOT EXISTS idx_notifications_unread ON notifications(recipient_user_id) WHERE read_at IS NULL;

		CREATE TABLE IF NOT EXISTS share_events (
			id               BIGSERIAL PRIMARY KEY,
			user_id          UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			source           VARCHAR(16) NOT NULL,
			format           VARCHAR(16) NOT NULL,
			template         VARCHAR(16) NOT NULL,
			channel          VARCHAR(16) NOT NULL,
			trip_id          UUID,
			destination_slug VARCHAR(80),
			created_at       TIMESTAMPTZ NOT NULL DEFAULT NOW()
		);

		-- GĐ2 (Stampa Pro) — bảng tạo sẵn theo đúng yêu cầu "thiết kế DB một lần", CHƯA có
		-- handler/endpoint đăng ký (xem pro.go để biết lý do: VERIFY_PURCHASE cần tích hợp thật
		-- với App Store Server API / Play Developer API; 2 webhook cần thay đổi middleware
		-- dùng chung để bỏ qua App Sign).
		CREATE TABLE IF NOT EXISTS pro_subscriptions (
			user_id          UUID PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
			plan             VARCHAR(10) CHECK (plan IN ('monthly','yearly')),
			status           VARCHAR(14) NOT NULL DEFAULT 'none' CHECK (status IN ('none','trial','active','grace_period','expired','revoked')),
			platform         VARCHAR(10) CHECK (platform IN ('ios','android')),
			store_product_id VARCHAR(64),
			started_at       TIMESTAMPTZ,
			expires_at       TIMESTAMPTZ,
			auto_renew       BOOLEAN NOT NULL DEFAULT false,
			updated_at       TIMESTAMPTZ NOT NULL DEFAULT NOW()
		);
		CREATE TABLE IF NOT EXISTS pro_purchase_transactions (
			id             UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			platform       VARCHAR(10) NOT NULL,
			transaction_id VARCHAR(128) NOT NULL,
			user_id        UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			created_at     TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			UNIQUE (platform, transaction_id)
		);
		CREATE TABLE IF NOT EXISTS pro_webhook_events (
			id                BIGSERIAL PRIMARY KEY,
			platform          VARCHAR(10) NOT NULL,
			external_id       VARCHAR(128) NOT NULL,
			notification_type VARCHAR(40),
			raw_payload       JSONB,
			processed_at      TIMESTAMPTZ,
			created_at        TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			UNIQUE (platform, external_id)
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

func boolFieldDefault(body map[string]interface{}, key string, def bool) bool {
	if b, ok := body[key].(bool); ok {
		return b
	}
	return def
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
func issueTokenPair(c *fiber.Ctx, tx pgx.Tx, appSecret, userID, deviceID string) (accessToken, refreshToken string, aerr *apperrors.AppError) {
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
		`INSERT INTO refresh_tokens (user_id, device_id, token_hash, expires_at) VALUES ($1,$2,$3,$4)`,
		userID, deviceID, tokenHash, time.Now().Add(refreshTokenTTL)); err != nil {
		return "", "", apperrors.ErrInternal
	}
	return accessToken, refreshToken, nil
}
