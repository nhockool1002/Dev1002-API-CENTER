-- Hệ thống Cấp phép & Quyền sử dụng (License/Entitlement) dùng chung cho mọi ứng dụng —
-- hạ tầng platform độc lập trong schema core (giống core.apps), KHÔNG phải app workspace
-- riêng (app_<code>). Giai đoạn này chỉ bổ sung bảng + API quản trị nội bộ; chưa có app
-- client nào gọi tới endpoint verify (xem internal/license) — thuần cộng thêm, không đổi
-- core.apps hay bất kỳ schema app_* nào, an toàn triển khai với các app đang kết nối.

CREATE TABLE IF NOT EXISTS core.license_plans (
    id             UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    app_code       VARCHAR(32) NOT NULL REFERENCES core.apps(app_code) ON DELETE CASCADE,
    plan_code      VARCHAR(50) NOT NULL,
    name           VARCHAR(150) NOT NULL,
    type           VARCHAR(20) NOT NULL CHECK (type IN ('one_time_key','subscription')),
    max_devices    INT NOT NULL DEFAULT 1 CHECK (max_devices > 0),
    duration_days  INT CHECK (duration_days IS NULL OR duration_days > 0),
    feature_flags  JSONB NOT NULL DEFAULT '{}',
    is_active      BOOLEAN NOT NULL DEFAULT true,
    created_at     TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (app_code, plan_code)
);

-- active_activations đếm số thiết bị đang kích hoạt (tăng/giảm nguyên tử cùng kiểu với
-- items.stock ở Motobrawl shop.go) để enforce max_activations bằng 1 UPDATE có điều kiện,
-- không cần khoá riêng/COUNT(*) FOR UPDATE.
CREATE TABLE IF NOT EXISTS core.license_keys (
    id                 UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    plan_id            UUID NOT NULL REFERENCES core.license_plans(id) ON DELETE CASCADE,
    app_code           VARCHAR(32) NOT NULL REFERENCES core.apps(app_code) ON DELETE CASCADE,
    key_code           VARCHAR(64) NOT NULL UNIQUE,
    status             VARCHAR(20) NOT NULL DEFAULT 'unused' CHECK (status IN ('unused','active','revoked','expired')),
    max_activations    INT NOT NULL DEFAULT 1 CHECK (max_activations > 0),
    active_activations INT NOT NULL DEFAULT 0,
    issued_to_user_id  TEXT,
    created_at         TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    activated_at       TIMESTAMPTZ,
    expires_at         TIMESTAMPTZ,
    revoked_at         TIMESTAMPTZ,
    revoked_reason     TEXT
);
CREATE INDEX IF NOT EXISTS idx_license_keys_app_status ON core.license_keys (app_code, status);

-- device_secret lưu ở dạng mã hoá AES-256-GCM (cryptoutil.Encryptor — cùng cơ chế đang
-- dùng cho core.apps.app_secret), không bao giờ lưu plaintext.
CREATE TABLE IF NOT EXISTS core.license_activations (
    id               UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    license_key_id   UUID NOT NULL REFERENCES core.license_keys(id) ON DELETE CASCADE,
    device_id        VARCHAR(150) NOT NULL,
    device_secret    TEXT NOT NULL,
    activated_at     TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    last_verified_at TIMESTAMPTZ,
    deactivated_at   TIMESTAMPTZ,
    UNIQUE (license_key_id, device_id)
);
CREATE INDEX IF NOT EXISTS idx_license_activations_key_device ON core.license_activations (license_key_id, device_id);

CREATE TABLE IF NOT EXISTS core.license_subscriptions (
    id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    app_code    VARCHAR(32) NOT NULL REFERENCES core.apps(app_code) ON DELETE CASCADE,
    user_id     TEXT NOT NULL,
    plan_id     UUID NOT NULL REFERENCES core.license_plans(id) ON DELETE CASCADE,
    status      VARCHAR(20) NOT NULL DEFAULT 'active' CHECK (status IN ('active','expired','cancelled')),
    started_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    expires_at  TIMESTAMPTZ,
    auto_renew  BOOLEAN NOT NULL DEFAULT false,
    source      TEXT,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_license_subscriptions_app_user ON core.license_subscriptions (app_code, user_id);
