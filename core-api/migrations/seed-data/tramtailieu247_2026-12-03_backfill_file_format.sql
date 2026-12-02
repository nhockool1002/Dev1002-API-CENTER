-- Khắc phục bug: SEARCH_DOCUMENTS bỏ qua "category"/"format" (xem commit sửa handleSearchDocuments
-- trong c_documents_public.go). Phần "format" cần cột file_format có giá trị để lọc theo, nhưng
-- cột này chưa từng được ghi ở bất kỳ đường insert nào trước đây (CREATE_DOCUMENT, K3 bulk import,
-- seedimport CLI) nên luôn NULL với mọi tài liệu đã có. Các đường insert đã được sửa để ghi đúng
-- từ nay; file này chỉ backfill dữ liệu ĐÃ tồn tại, suy ra từ phần mở rộng trong r2_key.
--
-- Idempotent: chỉ cập nhật các dòng file_format IS NULL; lần chạy sau không còn dòng nào khớp.
UPDATE app_tramtailieu247.documents
SET file_format = upper(substring(r2_key from '\.([A-Za-z0-9]+)$'))
WHERE file_format IS NULL AND r2_key ~ '\.[A-Za-z0-9]+$';
