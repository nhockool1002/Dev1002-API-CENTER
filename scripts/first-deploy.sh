#!/usr/bin/env bash
# Chạy 1 LẦN DUY NHẤT trên VPS aaPanel để khởi tạo thư mục triển khai lần đầu.
# Sau bước này, GitHub Actions (.github/workflows/deploy.yml) sẽ tự động
# `git pull` + `docker compose up -d --build` mỗi khi push lên nhánh main.
#
# Cách dùng: ssh vào VPS rồi chạy:
#   bash first-deploy.sh /www/wwwroot/dev1002-api-center
set -euo pipefail

REPO_URL="https://github.com/nhockool1002/Dev1002-API-CENTER.git"
TARGET_DIR="${1:?Cần truyền đường dẫn thư mục đích, VD: /www/wwwroot/dev1002-api-center}"

if [ -d "$TARGET_DIR/.git" ]; then
  echo "Thư mục $TARGET_DIR đã có git repo — bỏ qua bước clone."
else
  git clone "$REPO_URL" "$TARGET_DIR"
fi

cd "$TARGET_DIR"

if [ ! -f .env ]; then
  cp .env.example .env
  echo
  echo "!!! Đã tạo .env từ .env.example — BẮT BUỘC mở file .env và điền giá trị"
  echo "    thật cho DB_PASSWORD, REDIS_PASSWORD, ADMIN_JWT_SECRET,"
  echo "    SECRET_ENCRYPTION_KEY, PUBLIC_API_BASE_URL trước khi chạy tiếp."
  echo "    Gợi ý sinh chuỗi ngẫu nhiên mạnh: openssl rand -base64 32"
  echo
  exit 1
fi

docker compose build
docker compose up -d
echo
echo "Hoàn tất. Kiểm tra:"
echo "  docker compose ps"
echo "  curl http://127.0.0.1:8080/healthz"
