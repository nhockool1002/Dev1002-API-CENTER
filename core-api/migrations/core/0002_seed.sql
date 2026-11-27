-- Seed một tài khoản Super Admin mặc định để đăng nhập lần đầu.
-- !!! BẮT BUỘC đổi mật khẩu & xoay TOTP secret ngay sau khi triển khai production !!!
CREATE EXTENSION IF NOT EXISTS pgcrypto;

INSERT INTO core.admin_users (email, full_name, password_hash, role, totp_secret, totp_enabled, is_active)
VALUES (
    'admin@dev1002.local',
    'Super Admin',
    crypt('ChangeMe123!', gen_salt('bf')),
    'super_admin',
    'JBSWY3DPEHPK3PXP', -- base32 demo secret, add vào Google Authenticator rồi ĐỔI NGAY
    TRUE,
    TRUE
)
ON CONFLICT (email) DO NOTHING;
