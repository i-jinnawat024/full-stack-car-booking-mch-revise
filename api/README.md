# api (Go)

โครงสร้างแบบ **package by feature** + **ports & adapters** (ดูหัวข้อ "เรียกว่าอะไร" ด้านล่าง)

```
cmd/api/main.go            ต่อสาย: config → dependency → server → graceful shutdown
internal/
  config/                  env → struct (ล้มทันทีถ้าค่าผิด)
  auth/                    Principal, login/session, argon2id, CSRF, จำกัดการลองรหัส (authtest/ = store ในหน่วยความจำสำหรับเทสต์)
  booking/                 ★ โดเมนหลัก ไม่รู้จัก HTTP หรือ SQL
    booking.go             ชนิดข้อมูล Status/Action/Booking/Event
    statemachine.go        transition ที่อนุญาต (ตรงกับ migration — มีเทสต์กันคลาด)
    policy.go              ฟังก์ชันบริสุทธิ์ (ใคร, ใบไหน, ตอนไหน) → ทำอะไรได้
    rules.go               จองล่วงหน้าขั้นต่ำ (วันทำการ), validation
    service.go             commands: use case ทุกตัวผ่าน pipeline เดียว (run) + interface Store/Directory/Clock
    query.go               queries: Get/List + allowed_actions + interface Reader (ไม่ล็อก ไม่เขียน event)
    errors.go              sentinel errors (httpapi แปลงเป็น status + code)
  fleet/                   รถ: CRUD (admin เท่านั้น) + validation + interface Store
  people/                  สมาชิก/หน่วยงาน/โปรไฟล์ตัวเอง + กันแอดมินล็อกตัวเองออก
  platform/clock/          เวลาจริง (เทสต์ใช้เวลาปลอม)
  platform/apperr/         ชนิด error ที่ใช้ร่วมกัน (validation, duplicate, in-use) — booking/fleet/people ใช้ชนิดเดียวกัน
  store/                   Postgres adapter (pgx): implement booking.Store/Tx/Directory ด้วย SQL เขียนมือ
  settings/                ค่าตั้งที่ admin แก้ได้โดยไม่ deploy (ตอนนี้: จองล่วงหน้าขั้นต่ำ)
  migrate/                 ตัวรัน migration (SQL ล้วน, forward-only, checksum, advisory lock) ดู ADR-0007
  httpapi/                 HTTP adapter: /healthz, /auth/*, ใบจอง, รถ/สมาชิก/หน่วยงาน, problem+json ทั้งหมดผ่าน classify() จุดเดียว
cmd/adminctl/              สร้างผู้ใช้จากบรรทัดคำสั่ง (ผู้ดูแลคนแรก)
cmd/migrate/               `migrate up` / `migrate status` (รันเป็น one-off task ก่อน deploy)
db/                        migrations/NNNN_*.sql (ฝังใน binary ผ่าน embed.go) + เทสต์กับ Postgres จริง
```

## ทิศทางการพึ่งพา

```
httpapi ──► booking ◄── store (pgx)
               │
               ▼
             auth
```

`booking` ประกาศ interface ที่ตัวเองต้องการ (`Store`, `Tx`, `Directory`, `Clock`) ฝั่ง `store` มา implement
ไม่ใช่กลับกัน จึงเทสต์กฎธุรกิจได้โดยไม่มี DB (ดู `internal/booking/helpers_test.go`)

## คำสั่ง

```bash
make check     # gofmt + vet + test -race
make migrate   # apply migration ที่ค้าง (ต้องตั้ง DATABASE_URL)
make run       # ต้องตั้ง DATABASE_URL (ดูตาราง config ด้านล่าง); API ไม่ migrate เองตอนสตาร์ท
make docker    # build image (/api, /migrate, /adminctl)
make db-test   # เทสต์ schema (SQL) กับ Postgres ใน Docker
make store-test  # เทสต์ store (Go + use case จริง) กับ Postgres ใน Docker
```

## หน้าที่ของแต่ละชั้น (กฎอยู่ที่เดียว)

| ที่ | ตรวจอะไร |
|---|---|
| **DB** (`db/migrations`) | สิ่งที่ห้ามเกิดเด็ดขาด: รถ/คนขับซ้อนเวลา, transition ผิด, ที่นั่งไม่พอ, อนุมัติใบตัวเอง |
| **`booking` (Go)** | ใครทำอะไรได้, จองล่วงหน้าขั้นต่ำ, start ไม่เป็นอดีต, เขียน event, version conflict |
| **`httpapi`** | แปลง request/response, แปลง error → status + code (`problem.go`) ไม่มีกฎธุรกิจ |

ค่าที่ซ้ำกันสองที่ (enum, transition) มีเทสต์เทียบกับ migration ทั้งชุด (`schema_sync_test.go`) ถ้าแก้ฝั่งเดียวเทสต์จะแดง

## สมมติฐานที่เลือกเอง (ตรวจดู)

- **นับ "วันทำการ"** = จันทร์–ศุกร์ตามวันที่เวลาไทย *หลังวันนี้ ถึงวันเริ่มรวมวันเริ่ม* (ศุกร์ → เสาร์ = 0, ศุกร์ → จันทร์ = 1) ยังไม่มีปฏิทินวันหยุด
- **approver เห็นใบของ approver ด้วยกัน** (นอกหน่วยงาน) เพราะอนุมัติใบตัวเองไม่ได้ จึงต้องมีคนอื่นอนุมัติแทน query รายการฝั่ง store ต้องคืนชุดเดียวกับ `CanView`
- **`Requester.Role` ไม่ได้เก็บใน snapshot ของใบ** store ต้อง join จาก `users` (ถ้า role เปลี่ยนทีหลัง สิทธิ์อนุมัติของใบที่ค้างอยู่จะเปลี่ยนตาม)
- **เลขไมล์เป็นจำนวนเต็มหน่วย 0.01 กม.** (`Odometer`) กันปัญหาทศนิยม

## store (pgx)

- uuid แปลงเป็นข้อความใน SQL (`id::text`, `$1::uuid`) โดเมนจึงใช้ `string` ได้ ไม่ต้องมีชนิด uuid
- เลขไมล์: DB เป็น `numeric(10,2)` ฝั่ง Go เป็น `Odometer` (หน่วย 0.01) แปลงใน SQL
- `Get` ล็อกแถว (`FOR UPDATE`) คำสั่งที่มาพร้อมกันจึงเรียงคิว ส่วน `Update` ยังมี `WHERE version = $n` กั้นซ้ำอีกชั้น
- SQLSTATE `23P01` (รถ/คนขับซ้อนเวลา) → `ErrResourceConflict`, uuid ผิดรูปแบบ → `ErrNotFound`
- `make store-test` รัน use case จริงของ `booking` ผ่าน store กับ Postgres จริง (เทสต์ตัวเองข้ามไปถ้าไม่มี `TEST_DATABASE_URL`)
- เขียน SQL เองด้วย pgx ยังไม่ใช้ sqlc: ตอนนี้มี query ราว 10 ตัว ถ้าเพิ่มจนดูแลยาก (read side, list) ค่อยย้ายไป sqlc ได้โดยไม่กระทบ `booking`
- ชื่อหน่วยงานใน snapshot ใช้ `organizations.name` (ชื่อเต็ม) ไม่ใช่ `short_name`

## auth / session

ตัดสินใจไว้ใน [ADR-0006](../docs/adr/0006-session-cookie-auth-in-postgres.md)

- cookie `session` (HttpOnly, SameSite=Lax, Secure ตาม config) เก็บ token สุ่ม 32 ไบต์ ฐานข้อมูลเก็บแค่ `sha256(token)`
- ทุก request ที่ไม่ใช่ GET ต้องมี header `X-CSRF-Token` (ได้จาก login / `GET /auth/me`) และ body เป็น `application/json`
- login ผิดทุกกรณี (รหัสผิด, ไม่มีรหัสพนักงาน, บัญชีถูกปิด) ตอบเหมือนกันและใช้เวลาแฮชเท่ากัน; ผิด 10 ครั้ง/15 นาที (ต่อรหัสพนักงาน และต่อ IP) → 429
- ผู้ใช้ที่ `must_change_password` ทำได้แค่ `/auth/me`, `/auth/logout`, `/auth/change-password` อย่างอื่นได้ `PASSWORD_CHANGE_REQUIRED`
- เปลี่ยน/รีเซ็ตรหัสผ่านแล้ว session อื่นของผู้ใช้นั้นถูกยกเลิก
- error ทุกชนิดแปลงเป็น `problem+json` ที่ `httpapi/problem.go` (`classify`) จุดเดียว มีเทสต์ครอบทุก sentinel error ของ `booking` และ `auth`

### ตั้งค่า (environment)

| ตัวแปร | ค่าเริ่มต้น | หมายเหตุ |
|---|---|---|
| `DATABASE_URL` | – (บังคับ) | |
| `HTTP_ADDR` | `:8080` | |
| `COOKIE_SECURE` | `true` | ตั้ง `false` เฉพาะ dev บน http://localhost |
| `SESSION_TTL` | `12h` | อายุ absolute ไม่ต่ออัตโนมัติ |
| `TRUSTED_PROXY_HOPS` | `0` | หลัง CloudFront + ALB ใช้ `2` ตั้งผิดแล้วตัวจำกัดตาม IP จะผิด (ดู ADR) |
| `SHUTDOWN_TIMEOUT` | `20s` | |

### สร้างผู้ใช้คนแรก

```bash
DATABASE_URL=postgres://... PASSWORD='รหัสผ่านอย่างน้อย 8 ตัว' \
  go run ./cmd/adminctl create-user -employee-id 1001 -first สมชาย -last ใจดี \
  -org "ฝ่ายบริหาร" -role admin -mobile 0812345678 -must-change=false
```

รหัสผ่านอ่านจาก `PASSWORD` หรือบรรทัดแรกของ stdin เท่านั้น (ไม่รับจาก flag)

## endpoint ใบจอง

ให้บริการ 14 operation ตาม `openapi.yaml`: `GET/POST /bookings`, `GET/PATCH /bookings/{id}`, `GET /bookings/{id}/assignment-options` และ `GET /calendar/events` และ `GET /dashboard` (ดูสามหัวข้อถัดไป), และ `approve`, `reject`, `fleet-reject`, `resubmit`, `assign`, `cancel`, `complete` (ทุกตัวต้องมี session + `X-CSRF-Token` สำหรับ non-GET)

- handler บางมาก: อ่าน JSON แบบเข้มงวด → ตรวจรูปแบบ (version, ขนาดข้อความ, uuid, ชนิดเลขไมล์) → เรียก `booking.Service` → แปลงผลเป็น JSON. กฎสิทธิ์/สถานะ/เวลาอยู่ที่ `booking` ที่เดียว
- ผลของทุก command ผ่าน `Queries.Present` เพื่อใส่ `allowed_actions`, `km_start_suggested` (เลขไมล์ล่าสุดของรถ ตอน `assigned`) และ `last_note` (หมายเหตุของการปฏิเสธ/ยกเลิกที่ทำให้อยู่สถานะปัจจุบัน; หายไปเมื่อยื่นใหม่)
- id ที่ไม่ใช่ UUID ตอบ 404 ทันที (เหมือนใบที่ไม่มีสิทธิ์เห็น) ไม่ถึง DB
- `assign` ชนเวลา → 409 `RESOURCE_CONFLICT` พร้อม `conflicts` (ใบไหนถือรถ/คนขับอยู่) ค้นหลัง transaction ถูก rollback ถ้าค้นไม่ได้ก็ยังตอบ 409 แบบไม่มีรายละเอียด
- เวลาในผลลัพธ์เป็น UTC (`Z`); เลขไมล์เป็นทศนิยม 2 ตำแหน่งแบบตรงตัว (ไม่ผ่าน float) รับเข้า ≤ 8 หลักจำนวนเต็ม ≤ 2 ทศนิยม
- ถ้า command สำเร็จแต่ประกอบ response ไม่ได้ (DB สะดุดตอนอ่านกลับ) client จะได้ 500 ทั้งที่บันทึกแล้ว โหลดใบใหม่จะเห็นผลจริง
- **ยังไม่ทำ:** `GET /bookings/{id}/assignment-options` (ต้องมี vehicles/drivers endpoint ก่อน) และ `/calendar/events`

ชุดทดสอบ: `httpapi/bookings_test.go` (stub service: สัญญา request→call→response), `store/http_test.go` (ทั้ง stack บน Postgres จริง: สร้าง→แก้→อนุมัติ→ผู้จัดรถไม่อนุมัติ→ยื่นใหม่→จัดรถ→ชนเวลา→ยกเลิก→ปิดงาน)

### ตัวเลือกรถ/คนขับ (`assignment-options`)

admin เท่านั้น และเฉพาะใบที่ `assign` ได้ (`approved`/`assigned`; สถานะอื่น → 409 `ILLEGAL_TRANSITION` ใช้ `Check(ActionAssign)` ตัวเดียวกับ `assign`)

- กฎอยู่ใน `booking.VehicleReasons` (ฟังก์ชันบริสุทธิ์: `UNAVAILABLE`, `SEATS_TOO_FEW` = ผู้โดยสาร > ที่นั่ง ไม่นับคนขับ, `TIME_CONFLICT`) ส่วน store (`Candidates`) ตอบเฉพาะสิ่งที่ DB รู้: "ชนเวลากับใบ assigned อื่นไหม" ด้วย `during &&` เดียวกับ exclusion constraint, อ่านรถ+คนขับใน snapshot เดียว (REPEATABLE READ, read-only)
- ใบที่จัดรถอยู่แล้วไม่ชนตัวเอง (เปลี่ยนรถ/คนขับได้, ตัวปัจจุบันยังเลือกซ้ำได้); ชนเวลาแบบต่อกันพอดี (สิ้นสุด = เริ่ม) ไม่นับว่าชน
- แสดงรถทุกคัน (รวมที่ไม่พร้อมใช้งาน พร้อมเหตุผล) เรียงตามทะเบียน; คนขับเฉพาะที่ยังใช้งานอยู่ เรียงตามชื่อ
- เป็นภาพ ณ ขณะนั้น: `assign` ยังตรวจซ้ำและยังตอบ 409 `RESOURCE_CONFLICT` ได้ถ้ามีคนจัดตัดหน้า (เทสต์ยืนยันว่า option กับ `assign` ให้คำตอบตรงกัน)

### ปฏิทิน (`calendar/events`)

- ทุก role ที่ล็อกอินเรียกได้; แสดงเฉพาะ `approved` / `assigned` (ใบที่ผู้จัดรถไม่อนุมัติ รอ/ถูกปฏิเสธ ยกเลิก ไม่ขึ้น — ต่างจากระบบเดิมที่ยังโชว์ใบที่ผู้จัดรถไม่อนุมัติ)
- **masking ทำที่โดเมน** (`booking.SeesCalendarDetail`) ไม่ใช่ใน SQL: `approver`/`admin` ได้ `detail` (เลขใบ, วัตถุประสงค์, ชื่อผู้จอง, หน่วยงาน); role อื่นได้ `masked:true` และ **ไม่มีคีย์ `detail` เลย** (เทสต์ยืนยันว่า payload ไม่มีชื่อ/เลขใบ/ทะเบียน/หัวข้อ แม้เป็นใบของตัวเอง)
- approver เห็นรายละเอียดของ **ทุกหน่วยงาน** ตามสเปก (ต่างจากรายการใบ `GET /bookings` ที่เห็นเฉพาะหน่วยงานตัวเอง) — ถ้าไม่ต้องการ ให้จำกัดใน `SeesCalendarDetail`
- ช่วง `[from, to)` ปิด-เปิด, ต้อง RFC 3339 พร้อม offset (`+` ใน query ต้อง encode เป็น `%2B`), `to` > `from`, ยาวไม่เกิน 100 วัน (`booking.MaxCalendarSpan`) แทนการตัดผลลัพธ์เงียบๆ; เรียงตามเวลาเริ่ม แล้วตาม id

### dashboard (`GET /dashboard`, admin เท่านั้น)

- คำนวณจากใบจองโดยตรงทุกครั้ง ไม่เก็บสถานะ "กำลังใช้งาน" บนรถ (ต้นตอตัวเลขเพี้ยนของระบบเดิม); ทั้งสี่ตัวเลขมาจาก SQL คำสั่งเดียว (snapshot เดียว)
- "วันนี้" = `[00:00, 24:00)` เขตเวลา Asia/Bangkok ไม่ขึ้นกับเขตเวลาของเซิร์ฟเวอร์ (`date` ในผลก็เป็นวันที่ของ Bangkok); ใบที่คร่อมทั้งวันนับด้วย (ระบบเดิมไม่นับ)
- `bookings_today` และ `vehicles_in_use_now` นับเฉพาะใบ **`assigned`** ตามสเปก: ใบที่ปิดงานแล้ว (`completed`) ไม่นับ จึงเห็นตัวเลขลดลงเมื่อปิดงาน ไม่ใช่ "จำนวนเที่ยวของวันนี้ทั้งหมด" และรถที่ปิดงานก่อนเวลาสิ้นสุดตามแผนถือว่าว่างแล้ว (ระบบเดิมนับสถานะ 2–3 คือ approved/assigned; ถ้าต้องการนับ approved ด้วยหรือนับ completed ให้แก้ที่ `Store.Dashboard`)
- ช่วงเวลาเป็นปิด-เปิดเหมือนกฎชนเวลา: ใบที่จบเท่ากับเที่ยงคืนวันนี้ หรือกำลังจะเริ่มพอดีตอนนี้ ไม่นับว่า "ใช้งานอยู่" ก่อนเริ่ม และพ้นเวลาสิ้นสุดแล้วไม่นับ

### ค่าตั้งการจอง (`GET/PUT /settings/booking`)

- อ่านได้ทุกคนที่ล็อกอิน (ฟอร์มจองใช้แสดงกติกา) แก้ได้เฉพาะ admin; `PUT` แทนที่ทั้งค่า ต้องส่ง `min_lead.working_days` (0–365) ครบ ฟิลด์ที่ไม่รู้จักหรือพิมพ์ผิดเป็น 400 ไม่ใช่ถูกเมิน
- เก็บแถวเดียวใน `app_settings` (`booking.min_lead`); service จองอ่านแถวเดียวกันนี้ทุกครั้งที่สร้าง/แก้วันที่ จึงมีผลทันทีไม่ต้อง restart; ค่าในแถวที่หายหรือเสียเป็น error ไม่ใช่ค่าเริ่มต้นเงียบๆ
- ใบจองที่มีอยู่แล้วไม่ถูกตรวจใหม่ (กฎใช้กับการสร้างและการแก้วันที่เท่านั้น)

## migration

- ไฟล์ `db/migrations/NNNN_name.sql` เลขเรียงไม่ข้าม; `migrate up` ทำทีละไฟล์ใน transaction ของมันเอง บันทึก checksum ใน `schema_migrations`; แก้ไฟล์ที่รันแล้ว → ปฏิเสธ (เพิ่มไฟล์ใหม่แทน); ฐานข้อมูลที่ใหม่กว่า build → ปฏิเสธ; รันพร้อมกันหลายตัวได้ (advisory lock)
- บน AWS: รัน `/migrate up` เป็น one-off task จาก image เดียวกับ API (command override) ก่อน rollout เสมอ แล้วค่อยปล่อย API ตัวใหม่ — เหตุผลและทางเลือกอื่นอยู่ใน [ADR-0007](../docs/adr/0007-in-house-sql-migration-runner.md)
- เทสต์ migration (rollback ทั้งไฟล์ถ้าล้ม, ไฟล์ถูกแก้, DB ใหม่กว่าโค้ด, รันพร้อมกัน 6 ตัว) รันกับ `make store-test`

## read side

- `booking.Queries` แยกจาก `Service` (commands) `Get` คืนใบ + ประวัติ + `allowed_actions`, `List` คืนหน้า + `status_counts` (ครบทุกสถานะ เติม 0)
- ผู้ไม่มีสิทธิ์เห็นใบ → `ErrNotFound` เหมือนใบไม่มีอยู่
- **การเห็นใบมีสองที่ที่ต้องตรงกัน:** `CanView` (Go) กับ `visibility()` (SQL ใน `store/read.go`) `TestListVisibilityMatchesCanView` เทียบสองชุดนี้กับทุก role และทุกสถานะ แก้ฝั่งเดียวเทสต์แดง
- `status_counts` นับตามตัวกรองอื่นทั้งหมดยกเว้น `status`; `total` นับรวม `status`
- sort: `priority` (admin: approved → assigned → pending → completed; role อื่น: pending → approved → assigned → completed), `newest`, `start_asc` ทุกแบบมี `id` เป็นตัวตัดสินเสมอ หน้าจึงไม่ซ้ำ/ตกหล่น
- ค้นหาด้วย `ILIKE '%…%'` (escape `% _ \`) ไม่มี index ช่วย พอสำหรับหลักพัน–หมื่นใบ ถ้าช้าให้เพิ่ม `pg_trgm`
- `List` ทำ 2 query (นับต่อสถานะ + ดึงหน้า) ไม่ได้อ่านใน snapshot เดียวกัน ตัวเลขอาจต่างกันหนึ่งใบถ้ามีการเขียนแทรก

## รถ / สมาชิก / หน่วยงาน / โปรไฟล์

13 operation: `GET/POST /vehicles`, `GET/PATCH/DELETE /vehicles/{id}`, `GET/POST /users`, `GET/PATCH /users/{id}`, `GET/POST /organizations`, `PATCH /organizations/{id}`, `PATCH /auth/me` (หน่วยงานเป็นส่วนที่เพิ่มเอง เพราะตอนสร้างสมาชิกต้องมี `organization_id`)

- ทุกตัวเป็น **admin เท่านั้น** ยกเว้น `GET /organizations` (ผู้ใช้ที่ล็อกอินแล้วทุกคนอ่านได้) และ `PATCH /auth/me` (แก้ได้เฉพาะของตัวเอง: ชื่อ เบอร์ อีเมล — id มาจาก session ไม่รับจาก client)
- store เป็นคนละชนิดกับ `*store.Store` ของ booking (`store.Fleet()`, `store.People()`) เพราะชื่อเมธอด `List/Get` ชนกัน
- ซ้ำ → `409 DUPLICATE` พร้อม `errors[{field}]` (`plate`, `employee_id`, `name`), ลบรถที่มีใบจองอ้างอยู่ → `409 IN_USE` (ให้ตั้ง `unavailable` แทน), หน่วยงานที่ไม่มีจริงตอนสร้าง/แก้สมาชิก → `400` ฟิลด์ `organization_id`
- สมาชิก **ไม่ลบ** ใช้ `is_active=false`: ลบ session ของคนนั้นใน transaction เดียวกัน (เปิดใช้ใหม่ก็ไม่ฟื้น session เก่า) และล็อกอินไม่ได้ทันที
- เปลี่ยน role/หน่วยงานมีผลตั้งแต่ request ถัดไปของ session ที่เปิดอยู่ (session โหลดบัญชีปัจจุบันทุกครั้ง)
- **`SELF_LOCKOUT` (422)**: แอดมินปิดการใช้งานหรือลด role ของ *ตัวเอง* ไม่ได้ ทำให้มีแอดมินที่ใช้งานอยู่ ≥ 1 คนเสมอ (แก้ชื่อ/เบอร์ของตัวเองยังทำได้)
- `email`: ไม่ส่ง = ไม่แตะ, `null` = ลบ, ข้อความ = ตั้งใหม่

สมมติฐานที่เลือกเอง (ตรวจดู): ทะเบียน trim ช่องว่างหัวท้ายอย่างเดียว (ไม่ปรับช่องว่างกลาง, ซ้ำแบบ case-sensitive) · เลขไมล์ตั้งได้ตอนสร้างรถเท่านั้น หลังจากนั้นเปลี่ยนผ่านการจบงาน · ไม่มี optimistic concurrency (version) กับการแก้ของ admin · คนขับที่ถูกปิดการใช้งานแต่ยังมีใบที่ assigned ไว้ ไม่ถูกกัน (ยังไม่มีกฎใน business-rules) · `page=0` / `page_size=0` ถือว่าผิด ไม่ใช่ค่าเริ่มต้น

## ยังไม่มี (ตั้งใจ)

- `httpapi` ที่ generate จาก openapi.yaml (ตอนนี้ handler เขียนมือและมีเทสต์เทียบ openapi)
- migration แบบ `CREATE INDEX CONCURRENTLY` / ไม่อยู่ใน transaction, และ down migration (ตั้งใจ: ดู ADR-0007)
- ปฏิทินวันหยุด (นับวันทำการ), MFA, ตัวจำกัดอัตราที่ใช้ร่วมกันระหว่าง task
- ยังไม่ได้ push image ขึ้น ECR / ยังไม่ได้ลองบน ECS จริง (build และรันกับ Postgres ใน Docker แล้ว)
- ยังไม่มี `golangci-lint` (ไม่ได้ติดตั้งในเครื่อง)
- ไม่มี connection pool tuning / retry / timeout ต่อ query

## เรียกว่าอะไร

ไม่ใช่ Clean Architecture ตามหนังสือเป๊ะ ใกล้กับ **package by feature + ports & adapters (hexagonal)** มากกว่า
ร่วมกันคือ dependency rule (ชั้นนอกพึ่งชั้นใน) แต่แบ่งโฟลเดอร์ตามฟีเจอร์ ไม่ใช่ตามชั้น และไม่บังคับ interface ทุกที่
