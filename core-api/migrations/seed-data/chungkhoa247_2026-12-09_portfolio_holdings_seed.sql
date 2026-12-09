-- Dòng gốc danh mục sở hữu (symbol/name/sector/shares/cost_basis_total) cho app chungkhoa247.
-- Theo order format: portfolio_holdings chưa có API add/edit riêng — đội dev thêm thủ công.
-- current_price/price_history/price_forecast để trống, sẽ được API 3 (POST_PORTFOLIO_PRICE_UPDATE)
-- ghi đè mỗi giờ.
--
-- Idempotent: ON CONFLICT (symbol) DO NOTHING — chạy lại ở các lần deploy sau không ảnh hưởng
-- current_price/history/forecast đã được API cập nhật.
INSERT INTO app_chungkhoa247.portfolio_holdings (symbol, name, sector, shares, cost_basis_total) VALUES
('KBC', 'Tổng Công ty Phát triển Đô thị Kinh Bắc - CTCP', 'Bất động sản', 200, 5655650),
('SSI', 'CTCP Chứng khoán SSI', 'Chứng khoán', 84, 1559123),
('HVN', 'Tổng Công ty Hàng không Việt Nam - CTCP', 'Hàng không', 60, 1429423),
('SHB', 'Ngân hàng TMCP Sài Gòn - Hà Nội', 'Ngân hàng', 3, 39789)
ON CONFLICT (symbol) DO NOTHING;
