-- Seed gói ranh giới (boundary pack) cho Việt Nam — issue stamppaapp#8 mục 4. 1 file GeoJSON
-- gộp 63 tỉnh/thành (đã giản lược ~50m), mỗi feature có destination_slug khớp GET_DESTINATIONS.
--
-- Nguồn: geoBoundaries VNM ADM1 (https://www.geoboundaries.org/, Runfola et al. 2020, PLoS ONE
-- 15(4): e0231866) — license theo geoBoundaries ghi "tương thích CC-BY 4.0/ODbL, bắt buộc ghi
-- nguồn geoBoundaries". Dữ liệu gốc có 64 feature (63 tỉnh + Côn Đảo tách riêng) — đã gộp Côn
-- Đảo vào Bà Rịa–Vũng Tàu (Côn Đảo là huyện đảo thuộc tỉnh này, không phải tỉnh riêng) để khớp
-- đúng 63 destination_slug hiện có. Giản lược Douglas-Peucker ~50m, giữ topology.
--
-- File đã upload lên R2 (bucket dùng chung DEV/PROD, xem catalog seed trước) tại key
-- stampaapp/boundaries/VN/v2026-12-24.geojson.gz — 184267 bytes, sha256 bên dưới đã verify
-- khớp byte-for-byte giữa nội dung tải lên và tải xuống.
--
-- UPDATE thay vì INSERT ON CONFLICT vì boundary_packs có sẵn dòng country='VN' (storage_key
-- NULL) từ migration ban đầu — UPDATE tự idempotent, chạy lại nhiều lần vẫn ra cùng kết quả.
UPDATE app_stampaapp.boundary_packs
SET boundaries_version = '2026-12-24',
    format = 'geojson.gz',
    storage_key = 'stampaapp/boundaries/VN/v2026-12-24.geojson.gz',
    size_bytes = 184267,
    sha256 = 'fe6e68fc42d33fa8a46a54292fa923b312f27a4a9f4f26b4adb7ea1db4b8dd1e',
    destinations_count = 63,
    tolerance_m = 50,
    updated_at = NOW()
WHERE country = 'VN';

-- Phòng khi dòng country='VN' chưa tồn tại ở môi trường nào đó (chưa từng gọi GET_BOUNDARY_PACK
-- để tạo dòng mặc định) — INSERT bù, ON CONFLICT DO NOTHING nên không đụng UPDATE ở trên.
INSERT INTO app_stampaapp.boundary_packs (country, boundaries_version, format, storage_key, size_bytes, sha256, destinations_count, tolerance_m)
VALUES ('VN', '2026-12-24', 'geojson.gz', 'stampaapp/boundaries/VN/v2026-12-24.geojson.gz', 184267, 'fe6e68fc42d33fa8a46a54292fa923b312f27a4a9f4f26b4adb7ea1db4b8dd1e', 63, 50)
ON CONFLICT (country) DO NOTHING;
