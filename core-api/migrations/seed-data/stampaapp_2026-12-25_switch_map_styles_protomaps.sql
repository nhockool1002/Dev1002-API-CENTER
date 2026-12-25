-- Chuyển map_styles/map_attribution từ OpenFreeMap (tạm) sang Protomaps tự host trên
-- stampa-maps.nhutnm.id.vn (R2 + Cloudflare Custom Domain). #8 mục 2 (tự lưu dữ liệu bản đồ)
-- đã xong — Frontend đã verify Range/206, CORS, cache-control và nội dung 2 style mới (gồm
-- 62 tên đảo/đá Hoàng Sa - Trường Sa theo Thông tư 33/2024/TT-BTNMT) ở issue stamppaapp#9.
-- jsonb_set thay vì UPDATE đè nguyên cột value, để không mất các field khác (legal,
-- support_email, features...) nếu ai đã chỉnh qua Admin Dashboard.
--
-- Rollback nếu có lỗi sau khi áp dụng (theo đúng hướng dẫn Frontend đưa ở issue #9):
-- UPDATE app_stampaapp.app_configs SET value = jsonb_set(jsonb_set(value,
--   '{map_styles}', '{"dark": "https://tiles.openfreemap.org/styles/dark", "light": "https://tiles.openfreemap.org/styles/positron"}'::jsonb),
--   '{map_attribution}', '"OpenFreeMap © OpenMapTiles Data from OpenStreetMap"'::jsonb)
-- WHERE key = 'app_config';
UPDATE app_stampaapp.app_configs
SET value = jsonb_set(
	jsonb_set(value, '{map_styles}', '{"dark": "https://stampa-maps.nhutnm.id.vn/styles/v1/dark.json", "light": "https://stampa-maps.nhutnm.id.vn/styles/v1/light.json"}'::jsonb),
	'{map_attribution}', '"Protomaps © OpenStreetMap"'::jsonb
)
WHERE key = 'app_config';
