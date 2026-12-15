#!/usr/bin/env bash
# รันชุดทดสอบ schema กับ Postgres จริงใน container ชั่วคราว (ไม่แตะฐานข้อมูลอื่น)
#   ./run.sh                        # ใช้ postgres:16-alpine
#   PG_IMAGE=postgres:17-alpine ./run.sh
set -euo pipefail
cd "$(dirname "$0")"

IMAGE="${PG_IMAGE:-postgres:16-alpine}"
NAME="carbooking-schema-test-$$"

docker run -d --rm --name "$NAME" -e POSTGRES_PASSWORD=test "$IMAGE" >/dev/null
trap 'docker stop "$NAME" >/dev/null 2>&1 || true' EXIT

# image ของ Postgres จะ start ชั่วคราวเพื่อ init แล้ว restart: รอจนขึ้น "ready" ครั้งที่สอง
for _ in $(seq 1 120); do
  if [ "$(docker logs "$NAME" 2>&1 | grep -c 'ready to accept connections')" -ge 2 ]; then break; fi
  sleep 0.5
done

PSQL=(docker exec -i "$NAME" psql -U postgres -v ON_ERROR_STOP=1 -q)
# ไฟล์ migration เรียงตามเลข; SCHEMA=ไฟล์เดียว ไว้ทดลอง mutation
if [ -n "${SCHEMA:-}" ]; then
  "${PSQL[@]}" < "$SCHEMA"
else
  for f in ../migrations/*.sql; do "${PSQL[@]}" < "$f"; done
fi
# ผลลัพธ์ของ SELECT ทิ้ง (stdout) ให้เหลือเฉพาะ NOTICE PASS/FAIL (stderr)
"${PSQL[@]}" < schema_test.sql >/dev/null
