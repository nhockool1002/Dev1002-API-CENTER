#!/usr/bin/env bash
# Đồng bộ 100% dữ liệu từ PRODUCTION (VPS) về DEV (máy này), chạy mỗi khi bắt đầu
# phiên làm việc để DEV luôn khớp PRODUCTION, tránh miss dữ liệu khi test.
#
# !!! GHI ĐÈ TOÀN BỘ DB dev cục bộ — mọi dữ liệu chỉ có ở dev sẽ bị XÓA !!!
# Theo yêu cầu: không tách biệt secrets giữa 2 môi trường — script copy luôn cả
# SECRET_ENCRYPTION_KEY/ADMIN_JWT_SECRET từ Production vào .env dev để các cột đã
# mã hóa (app_secret, R2 secret_access_key...) giải mã đúng trên DEV.
#
# Yêu cầu trước khi chạy:
#   - Máy này đã SSH được vào VPS không cần mật khẩu (ssh-copy-id public key của máy
#     này vào VPS trước, hoặc dùng --ssh-key để chỉ định key riêng).
#   - docker compose của dự án đang chạy ở máy này (postgres + redis container).
#
# Cách dùng:
#   bash scripts/sync-prod-to-dev.sh
#   PROD_SSH_HOST=1.2.3.4 PROD_SSH_USER=root bash scripts/sync-prod-to-dev.sh
set -euo pipefail

PROD_SSH_HOST="${PROD_SSH_HOST:-107.174.156.33}"
PROD_SSH_PORT="${PROD_SSH_PORT:-22}"
PROD_SSH_USER="${PROD_SSH_USER:-root}"
PROD_PATH="${PROD_PATH:-/www/wwwroot/dev1002-api-center}"
PROD_PG_CONTAINER="${PROD_PG_CONTAINER:-dev1002_postgres}"
PROD_SSH_KEY="${PROD_SSH_KEY:-$HOME/.ssh/dev1002_prod_sync}"

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "${SCRIPT_DIR}/.." && pwd)"
DEV_ENV_FILE="${REPO_ROOT}/.env"
DEV_PG_CONTAINER="${DEV_PG_CONTAINER:-dev1002_postgres}"
DEV_REDIS_CONTAINER="${DEV_REDIS_CONTAINER:-dev1002_redis}"

SSH_OPTS=(-p "${PROD_SSH_PORT}" -o BatchMode=yes -o ConnectTimeout=10)
if [ -f "${PROD_SSH_KEY}" ]; then
  SSH_OPTS+=(-i "${PROD_SSH_KEY}" -o IdentitiesOnly=yes)
fi
ssh_prod() { ssh "${SSH_OPTS[@]}" "${PROD_SSH_USER}@${PROD_SSH_HOST}" "$@"; }

if [ ! -f "${DEV_ENV_FILE}" ]; then
  echo "Không tìm thấy ${DEV_ENV_FILE} — chạy 'cp .env.example .env' và điền giá trị dev trước." >&2
  exit 1
fi

echo "==> Kiểm tra SSH tới Production (${PROD_SSH_USER}@${PROD_SSH_HOST}:${PROD_SSH_PORT})..."
ssh_prod "echo ok" >/dev/null

echo "==> Đọc .env Production (chỉ trong bộ nhớ, không in ra)..."
PROD_ENV="$(ssh_prod "cat '${PROD_PATH}/.env'")"
PROD_DB_NAME="$(echo "${PROD_ENV}" | grep -E '^DB_NAME=' | head -1 | cut -d= -f2-)"
PROD_DB_USER="$(echo "${PROD_ENV}" | grep -E '^DB_USER=' | head -1 | cut -d= -f2-)"
PROD_SECRET_ENCRYPTION_KEY="$(echo "${PROD_ENV}" | grep -E '^SECRET_ENCRYPTION_KEY=' | head -1 | cut -d= -f2-)"
PROD_ADMIN_JWT_SECRET="$(echo "${PROD_ENV}" | grep -E '^ADMIN_JWT_SECRET=' | head -1 | cut -d= -f2-)"

if [ -z "${PROD_DB_NAME}" ] || [ -z "${PROD_DB_USER}" ]; then
  echo "Không đọc được DB_NAME/DB_USER từ .env Production." >&2
  exit 1
fi

DEV_DB_NAME="$(grep -E '^DB_NAME=' "${DEV_ENV_FILE}" | head -1 | cut -d= -f2-)"
DEV_DB_USER="$(grep -E '^DB_USER=' "${DEV_ENV_FILE}" | head -1 | cut -d= -f2-)"
DEV_REDIS_PASSWORD="$(grep -E '^REDIS_PASSWORD=' "${DEV_ENV_FILE}" | head -1 | cut -d= -f2-)"

if ! docker ps --format '{{.Names}}' | grep -qx "${DEV_PG_CONTAINER}"; then
  echo "Container ${DEV_PG_CONTAINER} chưa chạy — 'docker compose up -d' ở dev trước." >&2
  exit 1
fi

echo "==> Xóa sạch schema hiện có trên DEV (core, app_*) để ghi đè 100%..."
docker exec -i "${DEV_PG_CONTAINER}" psql -U "${DEV_DB_USER}" -d "${DEV_DB_NAME}" -v ON_ERROR_STOP=1 <<'SQL'
DO $$ DECLARE r RECORD; BEGIN
  FOR r IN (SELECT schema_name FROM information_schema.schemata
            WHERE schema_name NOT IN ('information_schema')
              AND schema_name NOT LIKE 'pg\_%') LOOP
    EXECUTE 'DROP SCHEMA IF EXISTS ' || quote_ident(r.schema_name) || ' CASCADE';
  END LOOP;
END $$;
CREATE SCHEMA public;
SQL

echo "==> Dump Production -> Restore thẳng vào DEV (pipe qua SSH, không lưu file tạm)..."
ssh_prod "docker exec ${PROD_PG_CONTAINER} pg_dump -U '${PROD_DB_USER}' -d '${PROD_DB_NAME}' -Fc --no-owner --no-acl" \
  | docker exec -i "${DEV_PG_CONTAINER}" pg_restore -U "${DEV_DB_USER}" -d "${DEV_DB_NAME}" --no-owner --no-acl

echo "==> Đồng bộ khóa mã hóa / JWT secret từ Production vào .env dev (không in giá trị)..."
cp "${DEV_ENV_FILE}" "${DEV_ENV_FILE}.bak"
if [ -n "${PROD_SECRET_ENCRYPTION_KEY}" ]; then
  sed -i.tmp "s#^SECRET_ENCRYPTION_KEY=.*#SECRET_ENCRYPTION_KEY=${PROD_SECRET_ENCRYPTION_KEY}#" "${DEV_ENV_FILE}"
fi
if [ -n "${PROD_ADMIN_JWT_SECRET}" ]; then
  sed -i.tmp "s#^ADMIN_JWT_SECRET=.*#ADMIN_JWT_SECRET=${PROD_ADMIN_JWT_SECRET}#" "${DEV_ENV_FILE}"
fi
rm -f "${DEV_ENV_FILE}.tmp"

echo "==> Xóa cache Redis dev (sẽ tự nạp lại từ Postgres khi có request đầu tiên)..."
if [ -n "${DEV_REDIS_PASSWORD}" ]; then
  docker exec "${DEV_REDIS_CONTAINER}" redis-cli -a "${DEV_REDIS_PASSWORD}" FLUSHALL >/dev/null 2>&1 || true
else
  docker exec "${DEV_REDIS_CONTAINER}" redis-cli FLUSHALL >/dev/null 2>&1 || true
fi

echo "==> Tạo lại container api-core dev để nạp .env mới (restart KHÔNG đọc lại .env)..."
(cd "${REPO_ROOT}" && docker compose up -d --force-recreate api-core) || true

echo
echo "Hoàn tất. DEV giờ khớp 100% với Production (schema core + app_*, cùng khóa mã hóa)."
echo "Backup .env dev trước khi sửa: ${DEV_ENV_FILE}.bak"
