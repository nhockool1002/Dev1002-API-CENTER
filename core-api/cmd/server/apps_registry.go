package main

// Mỗi ứng dụng khai báo API Endpoint của mình ngay trong code (xem
// internal/workspaces/kapinotes/routes.go làm ví dụ mẫu). Để một package app mới
// được nạp vào hệ thống, thêm 1 dòng import trống (_) cho nó ở đây — import trống
// vẫn chạy hàm init() của package đó, nơi gọi workspaces.RegisterEndpoint(...).
import (
	_ "dev1002-api-center/core-api/internal/workspaces/chungkhoa247"
	_ "dev1002-api-center/core-api/internal/workspaces/gamecongthanh"
	_ "dev1002-api-center/core-api/internal/workspaces/kapinotes"
	_ "dev1002-api-center/core-api/internal/workspaces/kbookmark"
	_ "dev1002-api-center/core-api/internal/workspaces/motobrawl"
	_ "dev1002-api-center/core-api/internal/workspaces/stampaapp"
	_ "dev1002-api-center/core-api/internal/workspaces/tramtailieu247"
)
