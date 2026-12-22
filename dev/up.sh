#!/usr/bin/env bash
# เปิดทั้งระบบในเครื่อง: Postgres (Docker) + API + เว็บ ที่ http://localhost:4200
#   ./dev/up.sh          เปิด (Ctrl-C ปิด API กับเว็บ; ฐานข้อมูลยังอยู่)
#   ./dev/up.sh reset    ลบฐานข้อมูล local ทิ้งเพื่อเริ่มใหม่
#
# บัญชีทดลองทุกคนใช้รหัสผ่าน DEV_PASSWORD ด้านล่าง ใช้ในเครื่องเท่านั้น (ทุก port ผูกกับ 127.0.0.1)
#   1001 พนักงาน · 2001 หัวหน้า · 3001 ผู้จัดรถ (admin) · 4001 และ 4002 คนขับ
set -euo pipefail
cd "$(dirname "$0")/.."

DEV_PASSWORD=carbooking-local
DB=carbooking-dev-db

if [ "${1:-}" = reset ]; then
  docker rm -f "$DB" >/dev/null 2>&1 || true
  docker volume rm "$DB" >/dev/null 2>&1 || true
  echo "ลบฐานข้อมูล local แล้ว"
  exit 0
fi

# Angular 22 รองรับ Node ^22.22.3 || ^24.15.0 || >=26.0.0
node_ok() {
  node -e 'const [a, b, c] = process.versions.node.split(".").map(Number);
    process.exit(a >= 26 || (a === 24 && b >= 15) || (a === 22 && (b > 22 || (b === 22 && c >= 3))) ? 0 : 1)' 2>/dev/null
}
if ! node_ok; then
  # shellcheck disable=SC1091
  . "${NVM_DIR:-$HOME/.nvm}/nvm.sh"
  nvm use 26 >/dev/null
fi

if ! docker start "$DB" >/dev/null 2>&1; then
  docker run -d --name "$DB" -v "$DB":/var/lib/postgresql/data \
    -e POSTGRES_PASSWORD=local -p 127.0.0.1:5434:5432 postgres:16-alpine >/dev/null
fi
# เช็คผ่าน TCP: ตอน init ครั้งแรก Postgres เปิดชั่วคราวเฉพาะ unix socket
for _ in $(seq 1 60); do
  docker exec "$DB" pg_isready -h 127.0.0.1 -U postgres >/dev/null 2>&1 && break
  sleep 0.5
done

export DATABASE_URL="postgres://postgres:local@127.0.0.1:5434/postgres?sslmode=disable"
mkdir -p api/bin
(cd api && go build -o bin/ ./cmd/api ./cmd/migrate ./cmd/adminctl)
api/bin/migrate up

psql() { docker exec -i "$DB" psql -U postgres -v ON_ERROR_STOP=1 -qtA "$@"; }
if [ "$(psql -c 'SELECT count(*) FROM users')" = 0 ]; then
  user() { # รหัส ชื่อ นามสกุล role เบอร์
    PASSWORD="$DEV_PASSWORD" api/bin/adminctl create-user -employee-id "$1" -first "$2" -last "$3" \
      -org "กองกลาง" -org-short "กก." -role "$4" -mobile "$5" -must-change=false
  }
  user 1001 สมชาย ใจดี user 0800000001
  user 2001 ปราณี มั่นคง approver 0800000002
  user 3001 วิชัย จัดการ admin 0800000003
  user 4001 สมศักดิ์ ขับดี driver 0800000004
  user 4002 มานะ ทางไกล driver 0800000005
  psql <<'SQL'
INSERT INTO vehicles (plate, vehicle_type, seats, status, last_odometer) VALUES
  ('ทด 1001', 'รถเก๋ง', 4, 'available', 12000),
  ('ทด 1002', 'รถตู้', 12, 'available', 45000.5),
  ('ทด 1003', 'รถกระบะ', 2, 'available', 8000);
SQL
fi

HTTP_ADDR=127.0.0.1:8090 COOKIE_SECURE=false api/bin/api &
API=$!
trap 'kill "$API" 2>/dev/null || true' EXIT
trap 'exit 0' INT TERM

cd web
[ -d node_modules ] || npm ci
npx ng serve --host 127.0.0.1 --port 4200 --proxy-config ../dev/proxy.conf.json
