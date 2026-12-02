-- Bộ migration chuẩn chạy ngay sau khi CREATE SCHEMA app_{app_code}.
-- Được thực thi với search_path đã trỏ vào schema của app đó (không cần tiền tố schema).
-- Theo mục 3.2 tài liệu Kiến trúc: "chạy bộ migration khởi tạo các bảng nền tảng
-- của app đó (users, devices, app_configs và các bảng nghiệp vụ riêng)".

CREATE TABLE IF NOT EXISTS users (
    id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    device_id   VARCHAR(128) UNIQUE,
    email       VARCHAR(150),
    extra_meta  JSONB NOT NULL DEFAULT '{}'::jsonb,
    -- Khoá tài khoản do vi phạm chính sách (Admin Dashboard -> Data Browser) — xem
    -- internal/workspaces/userlock.go. App đã tồn tại trước khi 3 cột này ra đời được
    -- backfill bởi ApplyUserLockColumns lúc server khởi động, không cần sửa gì ở đây.
    locked_at     TIMESTAMPTZ,
    locked_reason VARCHAR(500),
    locked_by     VARCHAR(255),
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
