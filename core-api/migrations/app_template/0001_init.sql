-- Bộ migration chuẩn chạy ngay sau khi CREATE SCHEMA app_{app_code}.
-- Được thực thi với search_path đã trỏ vào schema của app đó (không cần tiền tố schema).
-- Theo mục 3.2 tài liệu Kiến trúc: "chạy bộ migration khởi tạo các bảng nền tảng
-- của app đó (users, devices, app_configs và các bảng nghiệp vụ riêng)".

CREATE TABLE IF NOT EXISTS users (
    id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    device_id   VARCHAR(128) UNIQUE,
    email       VARCHAR(150),
    extra_meta  JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS devices (
    id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id     UUID REFERENCES users(id) ON DELETE CASCADE,
    device_id   VARCHAR(128) UNIQUE NOT NULL,
    platform    VARCHAR(20), -- android | ios
    app_version VARCHAR(30),
    last_seen_at TIMESTAMPTZ,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS app_configs (
    key         VARCHAR(100) PRIMARY KEY,
    value       JSONB NOT NULL DEFAULT '{}'::jsonb,
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
