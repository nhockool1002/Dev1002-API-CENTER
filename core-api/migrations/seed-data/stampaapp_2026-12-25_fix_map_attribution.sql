-- Sửa map_attribution: dòng ghi công "© OpenStreetMap contributors..." trước là placeholder
-- tự đoán, chưa đúng chuẩn OpenFreeMap yêu cầu. Frontend xác nhận lại ở issue stamppaapp#9
-- (comment 8053486449): khi còn dùng OpenFreeMap, dòng ghi công bắt buộc là
-- "OpenFreeMap © OpenMapTiles Data from OpenStreetMap" — sửa ngay vì không phụ thuộc việc khác.
UPDATE app_stampaapp.app_configs
SET value = jsonb_set(value, '{map_attribution}', '"OpenFreeMap © OpenMapTiles Data from OpenStreetMap"'::jsonb)
WHERE key = 'app_config';
