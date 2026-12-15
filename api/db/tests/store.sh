#!/usr/bin/env bash
# รันเทสต์ของ internal/store และ internal/migrate กับ Postgres จริงใน container ชั่วคราว
#   ./db/tests/store.sh                      # postgres:16-alpine
#   PG_IMAGE=postgres:17-alpine ./db/tests/store.sh
#   ./db/tests/store.sh -run TestOverlap -v   # อาร์กิวเมนต์ส่งต่อให้ go test
set -euo pipefail
cd "$(dirname "$0")/../.."

IMAGE="${PG_IMAGE:-postgres:16-alpine}"
NAME="carbooking-store-test-$$"

docker run -d --rm --name "$NAME" -e POSTGRES_PASSWORD=test -p 127.0.0.1::5432 "$IMAGE" >/dev/null
trap 'docker stop "$NAME" >/dev/null 2>&1 || true' EXIT

for _ in $(seq 1 120); do
  if [ "$(docker logs "$NAME" 2>&1 | grep -c 'ready to accept connections')" -ge 2 ]; then break; fi
  sleep 0.5
done

PORT="$(docker port "$NAME" 5432/tcp | head -n1 | sed 's/.*://')"
TEST_DATABASE_URL="postgres://postgres:test@127.0.0.1:${PORT}/postgres?sslmode=disable" \
  go test -race -count=1 ./internal/store ./internal/migrate "$@"
