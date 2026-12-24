-- Seed toạ độ trung tâm hành chính (centroid) + bán kính viewport ước lượng cho 63
-- tỉnh/thành VN hiện có trong destinations_catalog (issue stamppaapp#7/#8 — MapLibre
-- cần cái này để "bay tới" 1 tỉnh, vì chưa có polygon ranh giới thật). Toạ độ là
-- trung tâm hành chính (thủ phủ tỉnh/thành) theo kiến thức địa lý phổ thông, KHÔNG
-- phải centroid hình học polygon thật — đủ dùng cho viewport ban đầu, không dùng để
-- suy luận tỉnh theo điểm GPS (việc đó vẫn cần boundary_packs thật, xem #8 mục 4).
-- bbox_radius_km là ước lượng thô theo quy mô tỉnh (3 bậc: 25/45/70km), không phải
-- bán kính hình học chính xác.

UPDATE app_stampaapp.destinations_catalog SET centroid_lat = 10.386, centroid_lng = 105.435, bbox_radius_km = 45 WHERE country = 'VN' AND slug = 'an-giang';
UPDATE app_stampaapp.destinations_catalog SET centroid_lat = 10.5, centroid_lng = 107.168, bbox_radius_km = 45 WHERE country = 'VN' AND slug = 'ba-ria-vung-tau';
UPDATE app_stampaapp.destinations_catalog SET centroid_lat = 21.273, centroid_lng = 106.1946, bbox_radius_km = 45 WHERE country = 'VN' AND slug = 'bac-giang';
UPDATE app_stampaapp.destinations_catalog SET centroid_lat = 22.147, centroid_lng = 105.8348, bbox_radius_km = 45 WHERE country = 'VN' AND slug = 'bac-kan';
UPDATE app_stampaapp.destinations_catalog SET centroid_lat = 9.294, centroid_lng = 105.7215, bbox_radius_km = 25 WHERE country = 'VN' AND slug = 'bac-lieu';
UPDATE app_stampaapp.destinations_catalog SET centroid_lat = 21.1861, centroid_lng = 106.0763, bbox_radius_km = 25 WHERE country = 'VN' AND slug = 'bac-ninh';
UPDATE app_stampaapp.destinations_catalog SET centroid_lat = 10.2433, centroid_lng = 106.3756, bbox_radius_km = 25 WHERE country = 'VN' AND slug = 'ben-tre';
UPDATE app_stampaapp.destinations_catalog SET centroid_lat = 13.7757, centroid_lng = 109.2219, bbox_radius_km = 45 WHERE country = 'VN' AND slug = 'binh-dinh';
UPDATE app_stampaapp.destinations_catalog SET centroid_lat = 10.98, centroid_lng = 106.6519, bbox_radius_km = 25 WHERE country = 'VN' AND slug = 'binh-duong';
UPDATE app_stampaapp.destinations_catalog SET centroid_lat = 11.5357, centroid_lng = 106.9229, bbox_radius_km = 70 WHERE country = 'VN' AND slug = 'binh-phuoc';
UPDATE app_stampaapp.destinations_catalog SET centroid_lat = 10.9289, centroid_lng = 108.1021, bbox_radius_km = 70 WHERE country = 'VN' AND slug = 'binh-thuan';
UPDATE app_stampaapp.destinations_catalog SET centroid_lat = 9.1768, centroid_lng = 105.1524, bbox_radius_km = 45 WHERE country = 'VN' AND slug = 'ca-mau';
UPDATE app_stampaapp.destinations_catalog SET centroid_lat = 10.0452, centroid_lng = 105.7469, bbox_radius_km = 25 WHERE country = 'VN' AND slug = 'can-tho';
UPDATE app_stampaapp.destinations_catalog SET centroid_lat = 22.6666, centroid_lng = 106.2639, bbox_radius_km = 70 WHERE country = 'VN' AND slug = 'cao-bang';
UPDATE app_stampaapp.destinations_catalog SET centroid_lat = 16.0544, centroid_lng = 108.2022, bbox_radius_km = 25 WHERE country = 'VN' AND slug = 'da-nang';
UPDATE app_stampaapp.destinations_catalog SET centroid_lat = 12.6667, centroid_lng = 108.05, bbox_radius_km = 70 WHERE country = 'VN' AND slug = 'dak-lak';
UPDATE app_stampaapp.destinations_catalog SET centroid_lat = 12.0045, centroid_lng = 107.6877, bbox_radius_km = 70 WHERE country = 'VN' AND slug = 'dak-nong';
UPDATE app_stampaapp.destinations_catalog SET centroid_lat = 21.386, centroid_lng = 103.0231, bbox_radius_km = 70 WHERE country = 'VN' AND slug = 'dien-bien';
UPDATE app_stampaapp.destinations_catalog SET centroid_lat = 10.9447, centroid_lng = 106.8243, bbox_radius_km = 70 WHERE country = 'VN' AND slug = 'dong-nai';
UPDATE app_stampaapp.destinations_catalog SET centroid_lat = 10.4597, centroid_lng = 105.6334, bbox_radius_km = 45 WHERE country = 'VN' AND slug = 'dong-thap';
UPDATE app_stampaapp.destinations_catalog SET centroid_lat = 13.9833, centroid_lng = 108.0, bbox_radius_km = 70 WHERE country = 'VN' AND slug = 'gia-lai';
UPDATE app_stampaapp.destinations_catalog SET centroid_lat = 22.8233, centroid_lng = 104.9784, bbox_radius_km = 70 WHERE country = 'VN' AND slug = 'ha-giang';
UPDATE app_stampaapp.destinations_catalog SET centroid_lat = 20.5417, centroid_lng = 105.9139, bbox_radius_km = 25 WHERE country = 'VN' AND slug = 'ha-nam';
UPDATE app_stampaapp.destinations_catalog SET centroid_lat = 21.0285, centroid_lng = 105.8542, bbox_radius_km = 25 WHERE country = 'VN' AND slug = 'ha-noi';
UPDATE app_stampaapp.destinations_catalog SET centroid_lat = 18.3428, centroid_lng = 105.9057, bbox_radius_km = 45 WHERE country = 'VN' AND slug = 'ha-tinh';
UPDATE app_stampaapp.destinations_catalog SET centroid_lat = 20.9373, centroid_lng = 106.3145, bbox_radius_km = 25 WHERE country = 'VN' AND slug = 'hai-duong';
UPDATE app_stampaapp.destinations_catalog SET centroid_lat = 20.8449, centroid_lng = 106.6881, bbox_radius_km = 25 WHERE country = 'VN' AND slug = 'hai-phong';
UPDATE app_stampaapp.destinations_catalog SET centroid_lat = 9.7845, centroid_lng = 105.4701, bbox_radius_km = 25 WHERE country = 'VN' AND slug = 'hau-giang';
UPDATE app_stampaapp.destinations_catalog SET centroid_lat = 10.7769, centroid_lng = 106.7009, bbox_radius_km = 25 WHERE country = 'VN' AND slug = 'ho-chi-minh';
UPDATE app_stampaapp.destinations_catalog SET centroid_lat = 20.8171, centroid_lng = 105.3376, bbox_radius_km = 70 WHERE country = 'VN' AND slug = 'hoa-binh';
UPDATE app_stampaapp.destinations_catalog SET centroid_lat = 20.6464, centroid_lng = 106.0512, bbox_radius_km = 25 WHERE country = 'VN' AND slug = 'hung-yen';
UPDATE app_stampaapp.destinations_catalog SET centroid_lat = 12.2388, centroid_lng = 109.1967, bbox_radius_km = 70 WHERE country = 'VN' AND slug = 'khanh-hoa';
UPDATE app_stampaapp.destinations_catalog SET centroid_lat = 10.0124, centroid_lng = 105.0809, bbox_radius_km = 45 WHERE country = 'VN' AND slug = 'kien-giang';
UPDATE app_stampaapp.destinations_catalog SET centroid_lat = 14.3545, centroid_lng = 108.0076, bbox_radius_km = 70 WHERE country = 'VN' AND slug = 'kon-tum';
UPDATE app_stampaapp.destinations_catalog SET centroid_lat = 22.3864, centroid_lng = 103.4703, bbox_radius_km = 70 WHERE country = 'VN' AND slug = 'lai-chau';
UPDATE app_stampaapp.destinations_catalog SET centroid_lat = 11.9404, centroid_lng = 108.4583, bbox_radius_km = 70 WHERE country = 'VN' AND slug = 'lam-dong';
UPDATE app_stampaapp.destinations_catalog SET centroid_lat = 21.853, centroid_lng = 106.761, bbox_radius_km = 45 WHERE country = 'VN' AND slug = 'lang-son';
UPDATE app_stampaapp.destinations_catalog SET centroid_lat = 22.4809, centroid_lng = 103.9755, bbox_radius_km = 70 WHERE country = 'VN' AND slug = 'lao-cai';
UPDATE app_stampaapp.destinations_catalog SET centroid_lat = 10.533, centroid_lng = 106.413, bbox_radius_km = 45 WHERE country = 'VN' AND slug = 'long-an';
UPDATE app_stampaapp.destinations_catalog SET centroid_lat = 20.4341, centroid_lng = 106.1675, bbox_radius_km = 45 WHERE country = 'VN' AND slug = 'nam-dinh';
UPDATE app_stampaapp.destinations_catalog SET centroid_lat = 18.67, centroid_lng = 105.6818, bbox_radius_km = 70 WHERE country = 'VN' AND slug = 'nghe-an';
UPDATE app_stampaapp.destinations_catalog SET centroid_lat = 20.2506, centroid_lng = 105.9745, bbox_radius_km = 45 WHERE country = 'VN' AND slug = 'ninh-binh';
UPDATE app_stampaapp.destinations_catalog SET centroid_lat = 11.5674, centroid_lng = 108.9888, bbox_radius_km = 45 WHERE country = 'VN' AND slug = 'ninh-thuan';
UPDATE app_stampaapp.destinations_catalog SET centroid_lat = 21.3227, centroid_lng = 105.4023, bbox_radius_km = 45 WHERE country = 'VN' AND slug = 'phu-tho';
UPDATE app_stampaapp.destinations_catalog SET centroid_lat = 13.0882, centroid_lng = 109.2928, bbox_radius_km = 70 WHERE country = 'VN' AND slug = 'phu-yen';
UPDATE app_stampaapp.destinations_catalog SET centroid_lat = 17.4689, centroid_lng = 106.6222, bbox_radius_km = 70 WHERE country = 'VN' AND slug = 'quang-binh';
UPDATE app_stampaapp.destinations_catalog SET centroid_lat = 15.5736, centroid_lng = 108.474, bbox_radius_km = 70 WHERE country = 'VN' AND slug = 'quang-nam';
UPDATE app_stampaapp.destinations_catalog SET centroid_lat = 15.1214, centroid_lng = 108.8044, bbox_radius_km = 45 WHERE country = 'VN' AND slug = 'quang-ngai';
UPDATE app_stampaapp.destinations_catalog SET centroid_lat = 20.959, centroid_lng = 107.041, bbox_radius_km = 70 WHERE country = 'VN' AND slug = 'quang-ninh';
UPDATE app_stampaapp.destinations_catalog SET centroid_lat = 16.8163, centroid_lng = 107.1005, bbox_radius_km = 45 WHERE country = 'VN' AND slug = 'quang-tri';
UPDATE app_stampaapp.destinations_catalog SET centroid_lat = 9.6025, centroid_lng = 105.9739, bbox_radius_km = 45 WHERE country = 'VN' AND slug = 'soc-trang';
UPDATE app_stampaapp.destinations_catalog SET centroid_lat = 21.3256, centroid_lng = 103.9188, bbox_radius_km = 70 WHERE country = 'VN' AND slug = 'son-la';
UPDATE app_stampaapp.destinations_catalog SET centroid_lat = 11.31, centroid_lng = 106.0988, bbox_radius_km = 45 WHERE country = 'VN' AND slug = 'tay-ninh';
UPDATE app_stampaapp.destinations_catalog SET centroid_lat = 20.4463, centroid_lng = 106.3366, bbox_radius_km = 25 WHERE country = 'VN' AND slug = 'thai-binh';
UPDATE app_stampaapp.destinations_catalog SET centroid_lat = 21.5944, centroid_lng = 105.848, bbox_radius_km = 45 WHERE country = 'VN' AND slug = 'thai-nguyen';
UPDATE app_stampaapp.destinations_catalog SET centroid_lat = 19.8066, centroid_lng = 105.7852, bbox_radius_km = 70 WHERE country = 'VN' AND slug = 'thanh-hoa';
UPDATE app_stampaapp.destinations_catalog SET centroid_lat = 16.4637, centroid_lng = 107.5909, bbox_radius_km = 70 WHERE country = 'VN' AND slug = 'thua-thien-hue';
UPDATE app_stampaapp.destinations_catalog SET centroid_lat = 10.36, centroid_lng = 106.36, bbox_radius_km = 45 WHERE country = 'VN' AND slug = 'tien-giang';
UPDATE app_stampaapp.destinations_catalog SET centroid_lat = 9.9347, centroid_lng = 106.3453, bbox_radius_km = 25 WHERE country = 'VN' AND slug = 'tra-vinh';
UPDATE app_stampaapp.destinations_catalog SET centroid_lat = 21.8233, centroid_lng = 105.2144, bbox_radius_km = 70 WHERE country = 'VN' AND slug = 'tuyen-quang';
UPDATE app_stampaapp.destinations_catalog SET centroid_lat = 10.2397, centroid_lng = 105.9571, bbox_radius_km = 25 WHERE country = 'VN' AND slug = 'vinh-long';
UPDATE app_stampaapp.destinations_catalog SET centroid_lat = 21.3089, centroid_lng = 105.6049, bbox_radius_km = 25 WHERE country = 'VN' AND slug = 'vinh-phuc';
UPDATE app_stampaapp.destinations_catalog SET centroid_lat = 21.7229, centroid_lng = 104.9111, bbox_radius_km = 70 WHERE country = 'VN' AND slug = 'yen-bai';

-- Đổi app_configs.map_styles khỏi placeholder mapbox:// (MapLibre không mở được URI này) sang
-- style OpenFreeMap thật — TẠM THỜI CHỈ ĐỂ PHÁT TRIỂN, PM đã chốt dùng OpenFreeMap nhưng #8 mục 2
-- (tự lưu dữ liệu bản đồ trên R2) vẫn cần làm trước khi phát hành cho người dùng thật (issue
-- stamppaapp#7/#8). jsonb_set thay vì UPDATE đè nguyên cột value, để không mất các field khác
-- (legal, support_email, features...) nếu ai đã chỉnh qua Admin Dashboard.
UPDATE app_stampaapp.app_configs
SET value = jsonb_set(
	jsonb_set(value, '{map_styles}', '{"dark": "https://tiles.openfreemap.org/styles/dark", "light": "https://tiles.openfreemap.org/styles/positron"}'::jsonb),
	'{map_attribution}', '"© OpenStreetMap contributors · openstreetmap.org/copyright"'::jsonb
)
WHERE key = 'app_config';
