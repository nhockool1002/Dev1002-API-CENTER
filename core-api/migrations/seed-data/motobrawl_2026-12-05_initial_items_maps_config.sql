-- Seed dữ liệu cho Moto Brawl (motobrawl). File này CHẠY LẠI ở MỌI lần deploy (xem
-- .github/workflows/deploy.yml) nên mọi câu lệnh PHẢI idempotent (ON CONFLICT ... DO NOTHING /
-- DO UPDATE), không được giả định chỉ chạy đúng 1 lần.
--
-- Nguồn dữ liệu items: Sheet "Moto Brawl – Danh mục vật phẩm và giá" người dùng cung cấp
-- (danh sách item THẬT đang có trên Frontend), 2 tab "Vật phẩm" (78 dòng) + "Nâng cấp" (5 dòng).
-- Map vẫn là dữ liệu MẪU tối thiểu (đội game sẽ gửi đủ 20 map thật kèm min_lap_ms sau).
--
-- Quyết định khi chuyển từ Sheet (gom theo cột "Loại" dạng người đọc) sang schema items (PK
-- item_code toàn cục, cột "type" riêng theo items CHECK constraint ở routes.go):
--   - Loại -> type: "Xe"->bike, "Nhân vật"->char, "Vũ khí"->weapon, "Phụ kiện"->gear,
--     "Vật phẩm tiêu hao"->supply, "Màu sơn xe"->paint, "Màu áo nhân vật"->suit,
--     "Kiểu đồng hồ"->dash, (tab "Nâng cấp")->upgrade.
--   - ĐỤNG MÃ: "Màu sơn xe" và "Màu áo nhân vật" dùng trùng tên màu (red/blue/green/...) nhưng
--     items.item_code là PK DUY NHẤT toàn hệ thống (không theo từng type) -> đã thêm tiền tố
--     "suit_" cho toàn bộ mã màu áo nhân vật (suit_red, suit_blue, ...) để tránh đụng với mã màu
--     sơn xe (red, blue, ...) giữ nguyên không đổi. **CẦN XÁC NHẬN LẠI VỚI ĐỘI FRONTEND**: nếu
--     Frontend hiện đang gọi với mã "red" cho cả 2 loại, BUY_ITEM/EQUIP_ITEM slot=suit sẽ cần
--     gửi "suit_red" thay vì "red".
--   - starter=true (cấp sẵn lúc REGISTER, xem motobrawl/auth.go) CHỈ áp dụng đúng 4 món có giá 0
--     VÀ có ghi chú "Khởi đầu" trong Sheet: m_moped (bike), marine (char), fist (weapon),
--     red (paint) — khớp đúng mô tả REGISTER đã viết "xe/nhân vật/vũ khí/màu sơn mặc định".
--     Các món giá 0 KHÁC nhưng không có ghi chú "Khởi đầu" (glb, glb2 - bike; suit_stock - suit;
--     gp - dash) KHÔNG cấp sẵn — người chơi tự BUY_ITEM (miễn phí, giá 0) rồi EQUIP_ITEM khi muốn.
--   - sellable/sell_price: mọi món giá 0 (starter hoặc không) đặt sellable=false, sell_price=0
--     (tránh việc bán lại món miễn phí sinh xu). Món có giá > 0 đặt sellable=true,
--     sell_price = 50% giá mua (floor), theo đúng tỉ lệ bán lại đã dùng khi test (sayain
--     1200->600, m_sr 50,000,000->25,000,000 khớp số liệu mẫu ban đầu).
--   - Nhóm "upgrade" (armor/engine/cc/tires/nitro, tab "Nâng cấp"): price = giá Cấp 1,
--     level_prices = đúng 6 giá Cấp 1..Cấp 6 trong Sheet, max_level=6, stackable=false,
--     sellable=false (nâng cấp không bán lại được, theo UPGRADE_ITEM ở shop.go).
--   - meta (JSONB, cột có sẵn trong schema): bike lưu base_speed_kmh (cột "Tốc độ gốc (km/h)"
--     trong Sheet, không có cột riêng trong DB). 4 xe có ghi chú "Chỉ dùng màu gốc"
--     (m_r15/m_r6/m_sr/m_ex) thêm paint_locked=true — CHỈ LƯU ĐỂ THAM KHẢO, EQUIP_ITEM hiện CHƯA
--     chặn đổi màu sơn cho các xe này (business rule mới, ngoài 20 API gốc) — cần đội game xác
--     nhận có muốn thêm logic chặn này không trước khi coi là hoàn chỉnh.
SET search_path TO app_motobrawl, public;

INSERT INTO items (item_code, type, name, price, level_prices, sell_price, stackable, max_level, stock, sellable, starter, active, sort_order, meta) VALUES
	-- Xe (bike) — Tốc độ gốc (km/h) lưu vào meta.base_speed_kmh
	('m_moped',  'bike', 'Xe máy 50',          0,         NULL, 0,         false, 0, NULL, false, true,  true, 1,  '{"base_speed_kmh":187}'::jsonb),
	-- sport/naked/cruiser: loại bỏ khỏi cửa hàng + kho đồ theo yêu cầu người dùng 2026-12-05
	-- (active=false, không xoá hẳn vì chưa chắc có người chơi nào đã sở hữu từ trước).
	('sport',    'bike', 'Sport GP',           1500,      NULL, 750,       false, 0, NULL, true,  false, false, 2,  '{"base_speed_kmh":209}'::jsonb),
	('naked',    'bike', 'Naked',              1200,      NULL, 600,       false, 0, NULL, true,  false, false, 3,  '{"base_speed_kmh":205}'::jsonb),
	('cruiser',  'bike', 'Cruiser V-Twin',     1500,      NULL, 750,       false, 0, NULL, true,  false, false, 4,  '{"base_speed_kmh":204}'::jsonb),
	('glb',      'bike', 'Mô tô 3D đen',       0,         NULL, 0,         false, 0, NULL, false, false, true, 5,  '{"base_speed_kmh":209}'::jsonb),
	('glb2',     'bike', 'Siêu mô tô 3D',      0,         NULL, 0,         false, 0, NULL, false, false, true, 6,  '{"base_speed_kmh":209}'::jsonb),
	('m_kx',     'bike', 'Cào cào mini 85',    2000,      NULL, 1000,      false, 0, NULL, true,  false, true, 7,  '{"base_speed_kmh":197}'::jsonb),
	('m_ebike',  'bike', 'Cào cào điện Ve Sầu',2200,      NULL, 1100,      false, 0, NULL, true,  false, true, 8,  '{"base_speed_kmh":198}'::jsonb),
	('m_moto',   'bike', 'Mô tô cổ điển',      2400,      NULL, 1200,      false, 0, NULL, true,  false, true, 9,  '{"base_speed_kmh":206}'::jsonb),
	('m_sport1', 'bike', 'Sport Tia Chớp',     3200,      NULL, 1600,      false, 0, NULL, true,  false, true, 10, '{"base_speed_kmh":212}'::jsonb),
	('m_sport2', 'bike', 'Siêu Sport Hắc Long',4500,      NULL, 2250,      false, 0, NULL, true,  false, true, 11, '{"base_speed_kmh":214}'::jsonb),
	('m_r15',    'bike', 'Sport R150',         3800,      NULL, 1900,      false, 0, NULL, true,  false, true, 12, '{"base_speed_kmh":210,"paint_locked":true}'::jsonb),
	('m_r6',     'bike', 'Sport R600',         6000,      NULL, 3000,      false, 0, NULL, true,  false, true, 13, '{"base_speed_kmh":218,"paint_locked":true}'::jsonb),
	('m_sr',     'bike', 'Sport SR1000',       50000000,  NULL, 25000000,  false, 0, NULL, true,  false, true, 14, '{"base_speed_kmh":500,"paint_locked":true}'::jsonb),
	('m_ex',     'bike', 'Côn tay EX 150',     99999999,  NULL, 49999999,  false, 0, NULL, true,  false, true, 15, '{"base_speed_kmh":310,"paint_locked":true}'::jsonb),

	-- Nhân vật (char)
	('marine',    'char', 'Lính không gian',     0,    NULL, 0,    false, 0, NULL, false, true,  true, 1,  NULL),
	('mannequin', 'char', 'Ma-nơ-canh',          600,  NULL, 300,  false, 0, NULL, true,  false, true, 2,  NULL),
	('santa',     'char', 'Ông già Noel',        1200, NULL, 600,  false, 0, NULL, true,  false, true, 3,  NULL),
	('santa2',    'char', 'Ông già Noel xưởng quà',1400,NULL, 700,  false, 0, NULL, true,  false, true, 4,  NULL),
	('soldier',   'char', 'Lính viễn tưởng',     1500, NULL, 750,  false, 0, NULL, true,  false, true, 5,  NULL),
	('rogue',     'char', 'Đạo tặc trùm mũ',     1500, NULL, 750,  false, 0, NULL, true,  false, true, 6,  NULL),
	('skeleton',  'char', 'Chiến binh xương',    1600, NULL, 800,  false, 0, NULL, true,  false, true, 7,  NULL),
	('plague',    'char', 'Bác sĩ dịch hạch',    1700, NULL, 850,  false, 0, NULL, true,  false, true, 8,  NULL),
	('knight',    'char', 'Hiệp sĩ giáp sắt',    1800, NULL, 900,  false, 0, NULL, true,  false, true, 9,  NULL),
	('astro',     'char', 'Phi hành gia',        1800, NULL, 900,  false, 0, NULL, true,  false, true, 10, NULL),
	('ninja',     'char', 'Ninja',               2000, NULL, 1000, false, 0, NULL, true,  false, true, 11, NULL),
	('vampire',   'char', 'Ma cà rồng',          2000, NULL, 1000, false, 0, NULL, true,  false, true, 12, NULL),
	('cyborg',    'char', 'Người máy',           2200, NULL, 1100, false, 0, NULL, true,  false, true, 13, NULL),
	('barbarian', 'char', 'Chiến binh man di',   2200, NULL, 1100, false, 0, NULL, true,  false, true, 14, NULL),
	('troll',     'char', 'Quỷ khổng lồ',        2600, NULL, 1300, false, 0, NULL, true,  false, true, 15, NULL),
	('samurai',   'char', 'Samurai',             2800, NULL, 1400, false, 0, NULL, true,  false, true, 16, NULL),
	('dragon',    'char', 'Long nhân',           3000, NULL, 1500, false, 0, NULL, true,  false, true, 17, NULL),

	-- Vũ khí (weapon)
	('fist',  'weapon', 'Tay không',     0,    NULL, 0,    false, 0, NULL, false, true,  true, 1, NULL),
	('bat',   'weapon', 'Gậy bóng chày', 500,  NULL, 250,  false, 0, NULL, true,  false, true, 2, NULL),
	('chain', 'weapon', 'Xích sắt',      1200, NULL, 600,  false, 0, NULL, true,  false, true, 3, NULL),
	('baton', 'weapon', 'Dùi cui điện',  2200, NULL, 1100, false, 0, NULL, true,  false, true, 4, NULL),

	-- Phụ kiện (gear)
	('rain',    'gear', 'Lốp đi mưa',        900,  NULL, 450,  false, 0, NULL, true, false, true, 1, NULL),
	('led',     'gear', 'Đèn pha LED',       700,  NULL, 350,  false, 0, NULL, true, false, true, 2, NULL),
	('radar',   'gear', 'Máy dò cảnh sát',   1100, NULL, 550,  false, 0, NULL, true, false, true, 3, NULL),
	('guard',   'gear', 'Giáp bảo hộ',       1200, NULL, 600,  false, 0, NULL, true, false, true, 4, NULL),
	('tank',    'gear', 'Bình xăng lớn',     900,  NULL, 450,  false, 0, NULL, true, false, true, 5, NULL),
	('sponsor', 'gear', 'Hợp đồng tài trợ',  2500, NULL, 1250, false, 0, NULL, true, false, true, 6, NULL),

	-- Vật phẩm tiêu hao (supply) — stackable=true, dùng trong USE_ITEM/BUY_ITEM qty>1
	('kit',    'supply', 'Bộ sửa xe nhanh',    250,  NULL, 125, true, 0, NULL, true, false, true, 1, NULL),
	('nos',    'supply', 'Bình nitro phụ',     200,  NULL, 100, true, 0, NULL, true, false, true, 2, NULL),
	('shield', 'supply', 'Khiên chống té',     300,  NULL, 150, true, 0, NULL, true, false, true, 3, NULL),
	('sayain', 'supply', 'Sayain',             1200, NULL, 600, true, 0, NULL, true, false, true, 4, NULL),
	('dash',   'supply', 'Siêu tốc',           400,  NULL, 200, true, 0, NULL, true, false, true, 5, NULL),
	('snack',  'supply', 'Cơm hộp mang theo',  150,  NULL, 75,  true, 0, NULL, true, false, true, 6, NULL),
	-- vientanghinh (yêu cầu người dùng 2026-12-06): hiện trong cửa hàng để người chơi biết tới,
	-- nhưng KHÔNG mua được bằng xu — chỉ admin tặng qua ADMIN_GIVE_ITEM/thư/sự kiện (purchasable
	-- = false, set riêng dưới cùng file này). sellable=false để chặn người chơi "rút xu" từ món
	-- được tặng miễn phí. Hiệu ứng (tàng hình/xuyên vật cản/mất dấu cảnh sát/bất tử 15s) do CLIENT
	-- tự xử lý khi USE_ITEM trừ 1 lượt — server chỉ theo dõi số lượng, không có logic gameplay
	-- riêng (giống các món supply khác).
	('vientanghinh', 'supply', 'Viên nhộng tàng hình', 2000, NULL, 0, true, 0, NULL, false, false, true, 7,
		'{"description":"Trong 15s sử dụng: tàng hình, đi xuyên qua tất cả xe và vật cản trên đường, cảnh sát mất dấu, bất tử.","effect_duration_s":15}'::jsonb),

	-- Màu sơn xe (paint)
	('red',    'paint', 'Đỏ đua',    0,   NULL, 0,   false, 0, NULL, false, true,  true, 1,  NULL),
	('blue',   'paint', 'Xanh dương',200, NULL, 100, false, 0, NULL, true,  false, true, 2,  NULL),
	('green',  'paint', 'Xanh lá',   200, NULL, 100, false, 0, NULL, true,  false, true, 3,  NULL),
	('yellow', 'paint', 'Vàng',      200, NULL, 100, false, 0, NULL, true,  false, true, 4,  NULL),
	('orange', 'paint', 'Cam',       200, NULL, 100, false, 0, NULL, true,  false, true, 5,  NULL),
	('purple', 'paint', 'Tím',       200, NULL, 100, false, 0, NULL, true,  false, true, 6,  NULL),
	('cyan',   'paint', 'Xanh ngọc', 200, NULL, 100, false, 0, NULL, true,  false, true, 7,  NULL),
	('pink',   'paint', 'Hồng',      200, NULL, 100, false, 0, NULL, true,  false, true, 8,  NULL),
	('white',  'paint', 'Trắng',     300, NULL, 150, false, 0, NULL, true,  false, true, 9,  NULL),
	('black',  'paint', 'Đen nhám',  300, NULL, 150, false, 0, NULL, true,  false, true, 10, NULL),

	-- Màu áo nhân vật (suit) — mã có tiền tố "suit_" để tránh đụng item_code với "Màu sơn xe" (xem chú thích đầu file)
	('suit_stock',  'suit', 'Màu gốc', 0,   NULL, 0,   false, 0, NULL, false, false, true, 1,  NULL),
	('suit_red',    'suit', 'Đỏ',      150, NULL, 75,  false, 0, NULL, true,  false, true, 2,  NULL),
	('suit_blue',   'suit', 'Xanh dương',150,NULL, 75,  false, 0, NULL, true,  false, true, 3,  NULL),
	('suit_green',  'suit', 'Xanh lá', 150, NULL, 75,  false, 0, NULL, true,  false, true, 4,  NULL),
	('suit_yellow', 'suit', 'Vàng',    150, NULL, 75,  false, 0, NULL, true,  false, true, 5,  NULL),
	('suit_orange', 'suit', 'Cam',     150, NULL, 75,  false, 0, NULL, true,  false, true, 6,  NULL),
	('suit_purple', 'suit', 'Tím',     150, NULL, 75,  false, 0, NULL, true,  false, true, 7,  NULL),
	('suit_cyan',   'suit', 'Xanh ngọc',150, NULL, 75,  false, 0, NULL, true,  false, true, 8,  NULL),
	('suit_pink',   'suit', 'Hồng',    150, NULL, 75,  false, 0, NULL, true,  false, true, 9,  NULL),
	('suit_black',  'suit', 'Đen',     200, NULL, 100, false, 0, NULL, true,  false, true, 10, NULL),

	-- Kiểu đồng hồ (dash)
	('gp',     'dash', 'GP Digital',    0,   NULL, 0,   false, 0, NULL, false, false, true, 1, NULL),
	('analog', 'dash', 'Kim cổ điển',   300, NULL, 150, false, 0, NULL, true,  false, true, 2, NULL),
	('lcd',    'dash', 'LCD hổ phách',  400, NULL, 200, false, 0, NULL, true,  false, true, 3, NULL),
	('neon',   'dash', 'Neon',         600, NULL, 300, false, 0, NULL, true,  false, true, 4, NULL),
	('carbon', 'dash', 'Carbon đôi',    800, NULL, 400, false, 0, NULL, true,  false, true, 5, NULL),
	('mini',   'dash', 'Tối giản',      200, NULL, 100, false, 0, NULL, true,  false, true, 6, NULL),

	-- Nâng cấp (upgrade) — level_prices = đúng 6 giá Cấp 1..Cấp 6 từ tab "Nâng cấp"
	('armor',  'upgrade', 'Khung gia cố',      500, '[500,1200,2400,4000,6000,9000]'::jsonb,     0, false, 6, NULL, false, false, true, 1, NULL),
	('engine', 'upgrade', 'Độ máy',            700, '[700,1600,3000,5000,7500,11000]'::jsonb,    0, false, 6, NULL, false, false, true, 2, NULL),
	('cc',     'upgrade', 'Dung tích xi lanh', 800, '[800,1800,3200,5200,8000,12000]'::jsonb,     0, false, 6, NULL, false, false, true, 3, NULL),
	('tires',  'upgrade', 'Lốp bám đường',     500, '[500,1200,2400,4000,6000,9000]'::jsonb,     0, false, 6, NULL, false, false, true, 4, NULL),
	('nitro',  'upgrade', 'Bình Nitro',        600, '[600,1400,2600,4200,6500,9500]'::jsonb,     0, false, 6, NULL, false, false, true, 5, NULL)
ON CONFLICT (item_code) DO UPDATE SET
	type = EXCLUDED.type, name = EXCLUDED.name, price = EXCLUDED.price, level_prices = EXCLUDED.level_prices,
	sell_price = EXCLUDED.sell_price, stackable = EXCLUDED.stackable, max_level = EXCLUDED.max_level,
	stock = EXCLUDED.stock, sellable = EXCLUDED.sellable, starter = EXCLUDED.starter, active = EXCLUDED.active,
	sort_order = EXCLUDED.sort_order, meta = EXCLUDED.meta, updated_at = NOW();

-- Vài map mẫu để test SUBMIT_RESULT/GET_LEADERBOARD — đội game sẽ gửi đủ 20 map thật kèm
-- ngưỡng min_lap_ms chính xác theo từng map (xem mục 6 Order Format #16/#17).
INSERT INTO maps (map_id, name, default_laps, lap_length_m, min_lap_ms, active) VALUES
	('hem',      'Con Hẻm',       3, 900,  25000, true),
	('dongque',  'Đồng Quê',      2, 1500, 40000, true),
	('elephant', 'Núi Con Voi',   2, 2200, 55000, true)
ON CONFLICT (map_id) DO NOTHING;

-- Bản v88 (yêu cầu người dùng 2026-12-06): thêm 3 map mới. min_lap_ms (ngưỡng chống gian lận —
-- tốc độ trung bình tối đa cho phép) tính theo cùng cách các map trên: ~130-140 km/h, trong đúng
-- khoảng tốc độ của 3 map mẫu sẵn có (hem≈130, dongque≈135, elephant≈144 km/h) — KHÔNG có cột
-- "độ khó" riêng trong bảng maps (xem routes.go), và calcCoinsEarned (races.go) không phụ thuộc
-- map/độ khó/số vòng, chỉ phụ thuộc rank/racers/kos/missions — nên "độ khó" trong yêu cầu không
-- cần (và không có chỗ) lưu riêng; không đụng tới công thức thưởng hiện tại theo đúng yêu cầu.
INSERT INTO maps (map_id, name, default_laps, lap_length_m, min_lap_ms, active) VALUES
	('nordic',    'Bắc Âu',         3, 12261, 340000, true),
	('redcanyon', 'Hẻm Núi Đỏ',     3, 12816, 337000, true),
	('neonring',  'Vành Đai Neon',  3, 9547,  251000, true)
ON CONFLICT (map_id) DO NOTHING;

INSERT INTO app_config (key, value) VALUES
	('min_build',    '"v1"'::jsonb),
	('latest_build', '"v1"'::jsonb),
	('notice',       'null'::jsonb),
	('features',     '{"cheat": false, "forgot_password": false, "leaderboard": true}'::jsonb)
ON CONFLICT (key) DO NOTHING;

-- Batch 2: thêm cờ tính năng mới (task/checkin/giải đấu/sự kiện/hộp thư) vào features đã có sẵn.
-- Dùng UPDATE ... || (ghi đè/thêm key) thay vì INSERT vì key 'features' có thể đã tồn tại từ
-- trước (ON CONFLICT DO NOTHING ở trên sẽ không chạm tới) — lệnh này chạy lại mỗi lần vẫn an toàn.
UPDATE app_config SET value = value || '{"tasks": true, "tournaments": true, "events": true, "mailbox": true, "checkin": true}'::jsonb
WHERE key = 'features';

-- Đợt 3 (#56-57): cấu hình sự kiện "Đăng nhập liên tục" — bật/tắt, số ngày mốc, số xu thưởng và
-- nội dung thư đều chỉnh được qua Data Browser (bảng app_config, key='login_streak'), không có
-- màn CMS riêng, cùng cơ chế với bonus_limits (mục 1.1 shared design philosophy).
INSERT INTO app_config (key, value) VALUES
	('login_streak', '{"enabled": true, "target_days": 7, "reward_coins": 200, "mail_title": "Quà đăng nhập 7 ngày", "mail_body": "Cảm ơn bạn đã vào game 7 ngày liên tục.", "mail_expire_days": 30}'::jsonb)
ON CONFLICT (key) DO NOTHING;

-- Đợt 4 (#59): khối "telemetry" của GET_CONFIG — progress.go đọc TOÀN BỘ app_config theo kiểu
-- generic (mỗi key thành 1 trường top-level của response) nên không cần đổi code, chỉ cần seed
-- đúng 1 dòng này. Giá trị lấy ĐÚNG theo ví dụ của order doc (disabled_events: ["screen_view"] —
-- tạm tắt vì nhiều sự kiện nhất/ít giá trị phân tích nhất). "ưu tiên 58+59 — game bắt đầu thu dữ
-- liệu ngay" nên enabled=true thẳng từ đầu, không chờ bật tay qua Data Browser.
INSERT INTO app_config (key, value) VALUES
	('telemetry', '{"enabled": true, "sample_rate": 1.0, "perf_sample_rate": 0.25, "flush_seconds": 30, "max_batch": 50, "disabled_events": ["screen_view"]}'::jsonb)
ON CONFLICT (key) DO NOTHING;

-- Bản v0.0.1-beta-1 (mục 1): 50 map career hạng 6-10, đúng tên/hạng/số vòng mặc định/map trùm
-- của order doc. "open = false" (mục 1 order doc) = KHÔNG always_open; đi theo đúng cơ chế mở
-- khoá tuần tự sẵn có (sort_order, xem applyMapProgress ở mapprogress.go) nối dài từ map cuối
-- cùng hiện có (neonring, sort_order=23) — không cần đổi code, chỉ cần sort_order liên tục.
-- Map trùm (map_id kết thúc mỗi hạng, cột "Map trùm"="Có") không có cơ chế riêng ở backend
-- (không có cột "boss"); chỉ là map cuối cùng mở ra của hạng đó qua đúng chuỗi tuần tự này.
-- "Độ khó 5/5 cho tất cả" (order doc) KHÔNG có cột lưu riêng ở bảng maps (không ai yêu cầu trước
-- đây) — đây là giá trị HIỂN THỊ client tự vẽ, không cần backend trả.
-- lap_length_m/min_lap_ms: order doc KHÔNG cho khoảng cách/map thật (chỉ cho map_id/tên/hạng/số
-- vòng) — dùng TẠM giá trị placeholder cùng cỡ 3 map v88 (nordic/redcanyon/neonring, ~12000m/lap)
-- với ngưỡng chống gian lận NỚI hơn (144 km/h, min_lap_ms=300000) vì khoảng cách là giả định, nới
-- tay để không chặn nhầm người chơi hợp lệ trên dữ liệu đoán — CẦN đội game gửi min_lap_ms thật
-- theo từng map khi có (giống đúng việc đã treo với 3 map v88 trước đó).
INSERT INTO maps (map_id, name, default_laps, lap_length_m, min_lap_ms, active, sort_order, always_open) VALUES
	('h6_01',  'Ngõ Rắn Lượn',       4, 12000, 300000, true, 24, false),
	('h6_02',  'Chợ Lớn',            5, 12000, 300000, true, 25, false),
	('h6_03',  'Bến Bình Đông',      4, 12000, 300000, true, 26, false),
	('h6_04',  'Cầu Chữ Y',          4, 12000, 300000, true, 27, false),
	('h6_05',  'Phố Cổ',             4, 12000, 300000, true, 28, false),
	('h6_06',  'Hàng Xanh',          4, 12000, 300000, true, 29, false),
	('h6_07',  'Thủ Thiêm',          4, 12000, 300000, true, 30, false),
	('h6_08',  'Bảy Hiền',           4, 12000, 300000, true, 31, false),
	('h6_09',  'Lăng Cha Cả',        4, 12000, 300000, true, 32, false),
	('h6_10',  'Ngã Sáu',            4, 12000, 300000, true, 33, false),
	('h7_01',  'Đèo Bảo Lộc',        4, 12000, 300000, true, 34, false),
	('h7_02',  'Đèo Prenn',          5, 12000, 300000, true, 35, false),
	('h7_03',  'Dốc Tiên',           4, 12000, 300000, true, 36, false),
	('h7_04',  'Hồ Tuyền Lâm',       4, 12000, 300000, true, 37, false),
	('h7_05',  'Đồi Chè',            4, 12000, 300000, true, 38, false),
	('h7_06',  'Suối Vàng',          4, 12000, 300000, true, 39, false),
	('h7_07',  'Langbiang',          4, 12000, 300000, true, 40, false),
	('h7_08',  'Đèo Ngoạn Mục',      4, 12000, 300000, true, 41, false),
	('h7_09',  'Thung Lũng Sương',   4, 12000, 300000, true, 42, false),
	('h7_10',  'Đỉnh Gió Hú',        4, 12000, 300000, true, 43, false),
	('h8_01',  'Hòn Chồng',          4, 12000, 300000, true, 44, false),
	('h8_02',  'Mũi Né',             4, 12000, 300000, true, 45, false),
	('h8_03',  'Gành Đá Đĩa',        4, 12000, 300000, true, 46, false),
	('h8_04',  'Vịnh Vĩnh Hy',       4, 12000, 300000, true, 47, false),
	('h8_05',  'Đèo Cả',             4, 12000, 300000, true, 48, false),
	('h8_06',  'Vũng Rô',            4, 12000, 300000, true, 49, false),
	('h8_07',  'Đầm Ô Loan',         4, 12000, 300000, true, 50, false),
	('h8_08',  'Bãi Xép',            4, 12000, 300000, true, 51, false),
	('h8_09',  'Mũi Điện',           4, 12000, 300000, true, 52, false),
	('h8_10',  'Đèo Hải Vân',        4, 12000, 300000, true, 53, false),
	('h9_01',  'Trường Sơn',         5, 12000, 300000, true, 54, false),
	('h9_02',  'A Lưới',             4, 12000, 300000, true, 55, false),
	('h9_03',  'Khe Sanh',           4, 12000, 300000, true, 56, false),
	('h9_04',  'Đèo Đá Đẽo',         4, 12000, 300000, true, 57, false),
	('h9_05',  'Phong Nha',          4, 12000, 300000, true, 58, false),
	('h9_06',  'Đèo Ngang',          4, 12000, 300000, true, 59, false),
	('h9_07',  'Đường 20',           4, 12000, 300000, true, 60, false),
	('h9_08',  'Cổng Trời',          4, 12000, 300000, true, 61, false),
	('h9_09',  'Đồng Lộc',           4, 12000, 300000, true, 62, false),
	('h9_10',  'Đèo Mụ Giạ',         4, 12000, 300000, true, 63, false),
	('h10_01', 'Mã Pí Lèng',         4, 12000, 300000, true, 64, false),
	('h10_02', 'Ô Quy Hồ',           4, 12000, 300000, true, 65, false),
	('h10_03', 'Khau Phạ',           4, 12000, 300000, true, 66, false),
	('h10_04', 'Pha Đin',            4, 12000, 300000, true, 67, false),
	('h10_05', 'Dốc Thẩm Mã',        4, 12000, 300000, true, 68, false),
	('h10_06', 'Chín Khoanh',        4, 12000, 300000, true, 69, false),
	('h10_07', 'Đồng Văn',           4, 12000, 300000, true, 70, false),
	('h10_08', 'Lũng Cú',            4, 12000, 300000, true, 71, false),
	('h10_09', 'Tà Xùa',             4, 12000, 300000, true, 72, false),
	('h10_10', 'Nóc Nhà Đông Dương', 4, 12000, 300000, true, 73, false)
ON CONFLICT (map_id) DO NOTHING;

-- Bản beta-1 (mục 3): nâng latest_build lên "v100" (build của bản v0.0.1-beta-1) — giữ nguyên
-- định dạng "v<số>" sẵn có, không đổi min_build (order doc không yêu cầu đổi min_build, chỉ
-- latest_build). Dùng UPDATE (không phải INSERT) vì key này đã tồn tại từ seed ban đầu.
UPDATE app_config SET value = '"v100"'::jsonb, updated_at = NOW() WHERE key = 'latest_build';

-- Bản beta-5 (motobrawl_them_map_tokyo_night.md, 2026-12-16): map đặc biệt "Tokyo Night".
-- always_open=true, CÙNG NHÓM elephant/nordic/redcanyon/neonring (luôn mở, không theo chuỗi mở
-- khoá career). sort_order=74 = SAU map career cuối cùng hiện có (h10_10=73), KHÔNG chèn vào
-- giữa 24..73 (đã có người chơi tiến bộ dở dang qua chuỗi đó) — vẫn đúng tinh thần "sau neonring,
-- không chen vào giữa chuỗi career" của order doc: tokyo nằm hẳn sau toàn bộ chuỗi, không xen vào
-- quan hệ "next sort_order" giữa 2 map career liền kề nào. lap_length_m/min_lap_ms lấy ĐÚNG số
-- đo thật game cung cấp lần này (khác các map trước — không còn là placeholder).
INSERT INTO maps (map_id, name, default_laps, lap_length_m, min_lap_ms, active, sort_order, always_open) VALUES
	('tokyo', 'Tokyo Night', 3, 8622, 39191, true, 74, true)
ON CONFLICT (map_id) DO NOTHING;

-- Bản beta-5: nâng latest_build lên "v104" (build hiện tại của v0.0.1-beta-5) — order doc ghi
-- "nếu muốn cập nhật" (không bắt buộc) nhưng vẫn làm theo đúng cách đã làm ở beta-1 cho nhất quán.
UPDATE app_config SET value = '"v104"'::jsonb, updated_at = NOW() WHERE key = 'latest_build';

-- Tài khoản admin game (is_admin=true -> luôn nhận features.cheat=true ở GET_CONFIG, và là
-- tài khoản duy nhất được gọi ADMIN_RESET_ALL_DATA — xem admin.go) theo yêu cầu người dùng
-- 2026-12-05: username=admin. password_hash dưới đây tạo offline bằng CHÍNH
-- golang.org/x/crypto/bcrypt.GenerateFromPassword (cost=10) dùng ở handleRegister — không tự
-- chế thuật toán khác; mật khẩu gốc KHÔNG lưu trong repo, chỉ người đã nhận trực tiếp mới biết.
-- Idempotent: ON CONFLICT DO NOTHING (không ghi đè nếu tài khoản đã tồn tại, ví dụ sau khi đổi
-- mật khẩu); UPDATE is_admin=true riêng để đảm bảo cờ này luôn đúng dù tài khoản được tạo
-- trước đó bằng cách nào.
-- users_username_lower_key là UNIQUE INDEX một phần (WHERE username_lower IS NOT NULL) —
-- phải lặp lại đúng điều kiện WHERE trong ON CONFLICT để Postgres nhận diện đúng khoá này.
INSERT INTO users (username, username_lower, email, email_lower, password_hash, display_name, is_admin)
VALUES ('admin', 'admin', 'nhut.nguyenminh.it@gmail.com', 'nhut.nguyenminh.it@gmail.com',
        '$2a$10$FSof2lxjt/MEdiC1n1e58.VaYxt.refazU3JfsQM8e6fuLT0shAYK', 'Admin', true)
ON CONFLICT (username_lower) WHERE username_lower IS NOT NULL DO NOTHING;
UPDATE users SET is_admin = true WHERE username_lower = 'admin';

INSERT INTO wallets (user_id, coins)
SELECT id, 0 FROM users WHERE username_lower = 'admin'
ON CONFLICT (user_id) DO NOTHING;

-- Cấp đúng 4 món khởi đầu như REGISTER thường cấp (xem handleRegister ở auth.go), để tài
-- khoản admin không bị thiếu trang bị cơ bản khi vào game.
INSERT INTO inventory (user_id, item_code, qty, level)
SELECT u.id, i.item_code, 1, 0
FROM users u, items i
WHERE u.username_lower = 'admin' AND i.item_code IN ('m_moped', 'marine', 'fist', 'red')
ON CONFLICT (user_id, item_code) DO NOTHING;

INSERT INTO equipment (user_id, slot, item_code)
SELECT u.id, i.type, i.item_code
FROM users u, items i
WHERE u.username_lower = 'admin' AND i.item_code IN ('m_moped', 'marine', 'fist', 'red')
ON CONFLICT (user_id, slot) DO NOTHING;

-- Đợt 2 (motobrawl_api_orders_batch2.md + phụ lục): gp/suit_stock vừa chuyển sang starter=true
-- (xem routes.go) nên cấp bù 2 món này cho tài khoản admin game, giống REGISTER từ nay sẽ làm.
INSERT INTO inventory (user_id, item_code, qty, level)
SELECT u.id, i.item_code, 1, 0
FROM users u, items i
WHERE u.username_lower = 'admin' AND i.item_code IN ('gp', 'suit_stock')
ON CONFLICT (user_id, item_code) DO NOTHING;

INSERT INTO equipment (user_id, slot, item_code)
SELECT u.id, i.type, i.item_code
FROM users u, items i
WHERE u.username_lower = 'admin' AND i.item_code IN ('gp', 'suit_stock')
ON CONFLICT (user_id, slot) DO NOTHING;

-- elephant luôn mở (đúng ví dụ trong Order Format #31 GET_MAP_PROGRESS); order đề xuất 1/2/20.
UPDATE maps SET always_open = true, sort_order = 20 WHERE map_id = 'elephant';
UPDATE maps SET sort_order = 1 WHERE map_id = 'hem';
UPDATE maps SET sort_order = 2 WHERE map_id = 'dongque';

-- 3 map bản v88 không yêu cầu mở khoá (giống elephant) — xem khối INSERT INTO maps phía trên.
UPDATE maps SET always_open = true, sort_order = 21 WHERE map_id = 'nordic';
UPDATE maps SET always_open = true, sort_order = 22 WHERE map_id = 'redcanyon';
UPDATE maps SET always_open = true, sort_order = 23 WHERE map_id = 'neonring';

-- vientanghinh: hiện trong GET_CATALOG (active=true) nhưng KHÔNG mua được qua BUY_ITEM
-- (purchasable=false — xem shop.go handleBuyItem). Cột purchasable không có trong câu INSERT
-- INTO items phía trên (mặc định true cho mọi món cũ) nên set riêng ở đây.
UPDATE items SET purchasable = false WHERE item_code = 'vientanghinh';

-- checkin_rewards: mốc thưởng 7 ngày (Order Format #35/#36) — số liệu MẪU, chỉnh qua Data
-- Browser (bảng checkin_rewards) khi đội game chốt số thật.
INSERT INTO checkin_rewards (day, coins, items) VALUES
	(1, 100,  '[]'::jsonb),
	(2, 150,  '[]'::jsonb),
	(3, 200,  '[]'::jsonb),
	(4, 250,  '[]'::jsonb),
	(5, 300,  '[]'::jsonb),
	(6, 400,  '[]'::jsonb),
	(7, 500,  '[{"item_code":"sayain","qty":1}]'::jsonb)
ON CONFLICT (day) DO NOTHING;

-- bonus_limits: mức trần mỗi lần/mỗi ngày cho SPEND_COINS (kind=spend) và CLAIM_BONUS
-- (kind=earn) — Order Format #25/#26 yêu cầu "không có dòng cấu hình cho reason thì từ chối".
-- Số liệu MẪU (fuel tối đa 500/lần theo đúng ví dụ trong Order Format #25); chỉnh qua Data
-- Browser (bảng bonus_limits) khi đội game chốt số thật — không có API quản trị riêng cho bảng
-- này (dùng chung cơ chế Data Browser sẵn có, mục 1.1 shared design philosophy).
INSERT INTO bonus_limits (reason, kind, max_each, max_daily) VALUES
	('fuel',        'spend', 500,  2000),
	('rest',        'spend', 300,  1200),
	('repair',      'spend', 400,  1600),
	('entry_fee',   'spend', 1000, 5000),
	('photo',       'earn',  300,  900),
	('tour_stage',  'earn',  500,  1500),
	('pickup',      'earn',  200,  800),
	('consolation', 'earn',  150,  600)
ON CONFLICT (reason) DO NOTHING;

-- Đợt 3 (motobrawl_api_orders_batch3.md #25-26): SPEND_COINS không còn đọc bonus_limits (mức xu
-- cố định/khoảng xu theo reason viết trực tiếp trong code, xem spendRules ở wallet2.go) nên các
-- dòng kind=spend phía trên không còn dùng tới; CLAIM_BONUS bỏ hẳn reason pickup/consolation
-- (dời sang SUBMIT_RESULT) và đổi reason photo sang thưởng 1 lần/địa danh (photo_bonus_claims,
-- không còn trần ngày). Xoá bonus_usage trước vì có FK NOT NULL tới bonus_limits(reason).
DELETE FROM bonus_usage WHERE reason IN ('fuel', 'rest', 'repair', 'entry_fee', 'photo', 'pickup', 'consolation');
DELETE FROM bonus_limits WHERE reason IN ('fuel', 'rest', 'repair', 'entry_fee', 'photo', 'pickup', 'consolation');

-- tour_stage/cup_prize (CLAIM_BONUS đợt 3): max_daily giờ là SỐ LẦN tối đa mỗi ngày (không phải
-- tổng xu) — mặc định tour_stage 30 lần/ngày, cup_prize 10 lần/ngày theo đúng Order Format #26
-- mục 6; max_each không còn ý nghĩa (số xu mỗi lần do server tự tính, xem cupPrizeBase/rankPct ở
-- wallet2.go) nên để 1 cho khớp bonus_usage.amount=1 mỗi lần gọi thành công.
INSERT INTO bonus_limits (reason, kind, max_each, max_daily) VALUES
	('tour_stage', 'earn', 1, 30),
	('cup_prize',  'earn', 1, 10)
ON CONFLICT (reason) DO UPDATE SET kind = EXCLUDED.kind, max_each = EXCLUDED.max_each, max_daily = EXCLUDED.max_daily;
