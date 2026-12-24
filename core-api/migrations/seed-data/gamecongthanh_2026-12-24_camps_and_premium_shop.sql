-- Seed dữ liệu cho Game Công Thành (gamecongthanh). File này CHẠY LẠI ở MỌI lần deploy (xem
-- .github/workflows/deploy.yml) nên mọi câu lệnh PHẢI idempotent (ON CONFLICT ... DO UPDATE),
-- không được giả định chỉ chạy đúng 1 lần.
--
-- Nguồn dữ liệu:
--   - camps: y hệt src/api/mock/camps.json của FE repo nhockool1002/Citadel_Assault_Army_Commander_FE
--     (6 trại bot, level 1-3) — field name SQL (march_sec/gate_hp/respawn_min) đổi ngược lại
--     camelCase (marchSec/gateHp/respawnMin) ở GET_CAMPS (camps.go) để khớp đúng những gì game
--     đọc trực tiếp, không đổi tên.
--   - premium_shop_items: y hệt src/data/premium_shop.json (batch này chỉ có identity_token, 50
--     Kim Ngân/cái, theo đúng Order Format API 12).
SET search_path TO app_gamecongthanh, public;

INSERT INTO camps (id, name, level, march_sec, army, gate_hp, cover, loot, respawn_min, sort_order) VALUES
	('doi_sim', 'Trại cướp Đồi Sim', 1, 30,
	 '{"militia": 2}', 200, 0.60,
	 '{"gold": [70, 130], "resources": {"food": 40}, "items": {"hide": 1}}', 10, 1),
	('ben_song', 'Ổ cướp Bến Sông', 1, 45,
	 '{"militia": 4}', 240, 0.58,
	 '{"gold": [90, 160], "resources": {"food": 30, "wood": 40}, "items": {"fish_basket": 1}}', 10, 2),
	('rung_tram', 'Sơn trại Rừng Tràm', 2, 60,
	 '{"militia": 7, "spearman": 4, "archer": 2}', 420, 0.50,
	 '{"gold": [220, 360], "resources": {"wood": 120, "food": 60}, "items": {"speedup_5m": 1}}', 20, 3),
	('hang_doi', 'Sào huyệt Hang Dơi', 2, 75,
	 '{"militia": 5, "spearman": 6, "archer": 3}', 480, 0.48,
	 '{"gold": [260, 420], "resources": {"stone": 120, "food": 60}, "items": {"repair_kit": 1}}', 20, 4),
	('ai_bac', 'Đồn phản quân Ải Bắc', 3, 90,
	 '{"spearman": 9, "archer": 6, "shield": 4}', 800, 0.40,
	 '{"gold": [600, 950], "resources": {"wood": 200, "stone": 200, "food": 150}, "items": {"speedup_5m": 2}}', 30, 5),
	('thanh_hoang', 'Thành hoang Cổ Lũng', 3, 120,
	 '{"spearman": 8, "archer": 7, "shield": 4, "cavalry": 2}', 1000, 0.36,
	 '{"gold": [800, 1300], "resources": {"wood": 250, "stone": 300, "food": 200}, "items": {"speedup_5m": 2, "repair_kit": 1}}', 30, 6)
ON CONFLICT (id) DO UPDATE SET
	name = EXCLUDED.name, level = EXCLUDED.level, march_sec = EXCLUDED.march_sec, army = EXCLUDED.army,
	gate_hp = EXCLUDED.gate_hp, cover = EXCLUDED.cover, loot = EXCLUDED.loot, respawn_min = EXCLUDED.respawn_min,
	sort_order = EXCLUDED.sort_order;

INSERT INTO premium_shop_items (item, price, active) VALUES
	('identity_token', 50, true)
ON CONFLICT (item) DO UPDATE SET price = EXCLUDED.price, active = EXCLUDED.active, updated_at = NOW();
