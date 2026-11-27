-- dev1002-api-center : core schema (control-plane / quản trị tập trung)
-- Áp dụng theo "Tài liệu Đặc tả Kiến trúc & Kỹ thuật" mục 3.1, bổ sung các bảng
-- phục vụ Admin Dashboard (auth, RBAC, request logs) mà tài liệu UI/UX yêu cầu.

CREATE SCHEMA IF NOT EXISTS core;

CREATE TABLE IF NOT EXISTS core.apps (
    id               UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    app_code         VARCHAR(32) UNIQUE NOT NULL,
    app_name         VARCHAR(120) NOT NULL,
    schema_name      VARCHAR(40) UNIQUE NOT NULL,
    app_id           VARCHAR(64) UNIQUE NOT NULL,
    app_secret       VARCHAR(128) NOT NULL,
    secondary_secret VARCHAR(128),
    secondary_secret_expires_at TIMESTAMPTZ,
    android_package  VARCHAR(150),
    ios_bundle_id    VARCHAR(150),
    rate_limit_rpm   INT NOT NULL DEFAULT 120,
    status           VARCHAR(20) NOT NULL DEFAULT 'ACTIVE', -- ACTIVE | MAINTENANCE | SUSPENDED
    created_at       TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at       TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS core.app_endpoints (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    app_id          UUID NOT NULL REFERENCES core.apps(id) ON DELETE CASCADE,
    endpoint_code   VARCHAR(64) NOT NULL,
    http_method     VARCHAR(10) NOT NULL,
    route_path      VARCHAR(255) NOT NULL,
    description     VARCHAR(255),
    auth_level      VARCHAR(20) NOT NULL DEFAULT 'APP_SIGN', -- APP_SIGN | APP_SIGN_USER_JWT
    require_user_jwt BOOLEAN NOT NULL DEFAULT FALSE,
    is_enabled      BOOLEAN NOT NULL DEFAULT TRUE,
    maintenance     BOOLEAN NOT NULL DEFAULT FALSE,
    request_schema  JSONB NOT NULL DEFAULT '[]'::jsonb,   -- Phần 4: mô tả tham số
    success_sample  JSONB,                                 -- Phần 5: mẫu response thành công
    business_errors JSONB NOT NULL DEFAULT '[]'::jsonb,    -- Phần 6: mã lỗi riêng {code, http_status, message}
    changelog       JSONB NOT NULL DEFAULT '[]'::jsonb,    -- Phần 7
    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (app_id, http_method, route_path),
    UNIQUE (app_id, endpoint_code)
);

CREATE TABLE IF NOT EXISTS core.audit_logs (
    id              BIGSERIAL PRIMARY KEY,
    admin_email     VARCHAR(150) NOT NULL,
    action          VARCHAR(80) NOT NULL, -- CREATE_APP | ROTATE_SECRET | TOGGLE_ENDPOINT | EXPORT_API_DOC | LOGIN | LOGIN_FAILED ...
    target_app_code VARCHAR(32),
    payload         JSONB,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS core.admin_users (
    id            UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    email         VARCHAR(150) UNIQUE NOT NULL,
    full_name     VARCHAR(150) NOT NULL,
    password_hash VARCHAR(255) NOT NULL,
    role          VARCHAR(20) NOT NULL DEFAULT 'developer', -- super_admin | app_manager | developer
    totp_secret   VARCHAR(64),
    totp_enabled  BOOLEAN NOT NULL DEFAULT FALSE,
    is_active     BOOLEAN NOT NULL DEFAULT TRUE,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- Phạm vi ứng dụng được gán cho App Manager / Developer (Super Admin luôn toàn quyền)
CREATE TABLE IF NOT EXISTS core.admin_user_apps (
    admin_user_id UUID NOT NULL REFERENCES core.admin_users(id) ON DELETE CASCADE,
    app_id        UUID NOT NULL REFERENCES core.apps(id) ON DELETE CASCADE,
    PRIMARY KEY (admin_user_id, app_id)
);

-- SCR-07: Nhật ký & Tra cứu Lỗi (request thất bại HTTP 4xx/5xx từ Gateway)
CREATE TABLE IF NOT EXISTS core.request_logs (
    id            BIGSERIAL PRIMARY KEY,
    request_id    VARCHAR(40) NOT NULL,
    app_code      VARCHAR(32),
    endpoint_code VARCHAR(64),
    http_method   VARCHAR(10),
    route_path    VARCHAR(255),
    http_status   INT NOT NULL,
    error_code    VARCHAR(64),
    message       TEXT,
    client_ip     VARCHAR(64),
    created_at    TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_request_logs_request_id ON core.request_logs (request_id);
CREATE INDEX IF NOT EXISTS idx_request_logs_app_code ON core.request_logs (app_code, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_request_logs_error_code ON core.request_logs (error_code);
CREATE INDEX IF NOT EXISTS idx_app_endpoints_app_id ON core.app_endpoints (app_id);
