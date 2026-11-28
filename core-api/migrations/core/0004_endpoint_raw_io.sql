-- Cho phép 1 Endpoint khai báo nhận/trả dữ liệu NHỊ PHÂN THUẦN (file thật) thay vì bọc
-- trong JSON — dùng cho các API truyền file (VD: kapinotes SYNC_UPLOAD/SYNC_DOWNLOAD),
-- tránh phải base64 (tốn thêm ~33% dung lượng truyền). Chữ ký HMAC vẫn tính trên đúng
-- byte thô của body như mọi endpoint khác, không cần thay đổi cơ chế ký.
ALTER TABLE core.app_endpoints ADD COLUMN IF NOT EXISTS raw_body     BOOLEAN NOT NULL DEFAULT false;
ALTER TABLE core.app_endpoints ADD COLUMN IF NOT EXISTS raw_response BOOLEAN NOT NULL DEFAULT false;
