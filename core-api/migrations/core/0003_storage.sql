-- Cấu hình kết nối Cloudflare R2 (lưu trữ đối tượng, S3-compatible) dùng chung cho
-- toàn hệ thống. Mỗi ứng dụng (app_code) có 1 folder/prefix riêng bên trong cùng 1 bucket,
-- theo đúng mô hình cô lập Workspace nhưng áp dụng cho tầng lưu trữ file thay vì DB.
CREATE TABLE IF NOT EXISTS core.storage_settings (
    id                 SMALLINT PRIMARY KEY DEFAULT 1,
    provider           VARCHAR(20) NOT NULL DEFAULT 'r2',
    account_id         VARCHAR(64) NOT NULL,
    access_key_id      VARCHAR(128) NOT NULL,
    secret_access_key  VARCHAR(255) NOT NULL, -- mã hóa AES-256-GCM trước khi lưu (giống app_secret)
    bucket             VARCHAR(128) NOT NULL,
    public_base_url    VARCHAR(255),           -- tùy chọn: custom domain / r2.dev public URL
    updated_by         VARCHAR(150),
    updated_at         TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT storage_settings_singleton CHECK (id = 1)
);
