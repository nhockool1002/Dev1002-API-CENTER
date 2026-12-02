-- Khắc phục bug: documentSlug() cũ sinh slug dạng "/tai-lieu/{slug}-{uuid8}" (chứa "/"), nhưng
-- GET_DOCUMENT_DETAIL (route "/documents/:slug") chỉ so khớp đúng 1 segment path, nên MỌI tài
-- liệu đều 404 TRAM_DOCUMENT_NOT_FOUND. Xem commit sửa documentSlug() trong
-- d_documents_manage.go cho fix tại code; file này chỉ sửa dữ liệu ĐÃ seed trước đó.
--
-- Idempotent: lần chạy đầu strip tiền tố "/tai-lieu/" khỏi các slug hiện có; các lần sau
-- WHERE không còn khớp dòng nào -> no-op. An toàn chạy trước hay sau file seed INSERT khác
-- (tên file có ngày 2026-12-03, luôn sort sau "..._2026-12-02_...").
UPDATE app_tramtailieu247.documents
SET slug = regexp_replace(slug, '^/tai-lieu/', '')
WHERE slug LIKE '/tai-lieu/%';
