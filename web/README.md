# web — Angular SPA

Angular 22 (standalone components, signals, zoneless, reactive forms) · Vitest · SCSS. ดู [ADR-0003](../docs/adr/0003-use-angular-spa-for-frontend.md) และ [ADR-0008](../docs/adr/0008-frontend-api-types-from-openapi.md)

ต้องใช้ Node ≥ 22.22.3 / 24.15 / 26 (Angular CLI 22 บังคับ) — เครื่องนี้ใช้ `nvm use 26`

## คำสั่ง

```bash
npm install
npm start            # ng serve ที่ http://localhost:4200 ; proxy /api → http://localhost:8080 (proxy.conf.json)
npm test             # ng test (Vitest + jsdom) ; ใส่ -- --watch=false เมื่อรันครั้งเดียว
npm run build        # production → dist/web (ไฟล์ static สำหรับ S3/CloudFront)
npm run api:types    # generate src/app/api/schema.d.ts จาก ../openapi.yaml (ทำทุกครั้งที่แก้ spec)
```

รันคู่กับ API ในเครื่อง: ตั้ง `COOKIE_SECURE=false` ที่ API (cookie `Secure` ใช้บน `http://localhost` ไม่ได้) — frontend กับ API เป็น origin เดียวกันผ่าน proxy จึงไม่มี CORS เหมือนตอนอยู่หลัง CloudFront

## โครงสร้าง

```
src/app/
  api/        schema.d.ts (generate — ห้ามแก้มือ) + types.ts (ชื่อที่ใช้จริง)
  core/       session (ผู้ใช้ + CSRF token), api.interceptor, guards, api-error, format (เวลา Asia/Bangkok, label),
              time (datetime-local ↔ UTC), calendar (ตารางเดือน/ช่วงวัน/ใบจองที่ตกในวัน — ฟังก์ชันล้วน)
  shared/     form-error (กล่องแสดง error + รายการ field)
  features/   login · change-password · shell (เมนูซ้ายตาม role, บนมือถือเป็นแถบล่าง) · home (หน้าหลักของทุก role: งานที่รอคุณ + เที่ยวถัดไป) · dashboard (ส่วนของ admin ในหน้าหลัก: ตัวเลขวันนี้ + ปฏิทิน) · calendar (ทุก role)
              bookings/ รายการ (+filters) · booking-form (สร้าง/แก้ไข) · booking-detail (รายละเอียด+ประวัติ) · booking-print (ใบพิมพ์ A4) · booking-actions (ปุ่มคำสั่ง) · bookings-api
              admin/    vehicles · users (+รีเซ็ตรหัสผ่าน) · organizations · settings (จองล่วงหน้าขั้นต่ำ) · admin-api — เฉพาะ admin
```

## กติกาที่ใช้

- **Server เป็นผู้บังคับสิทธิ์** `roleGuard` และเมนูเป็นแค่การซ่อนลิงก์ที่เข้าไม่ได้ ไม่ใช่ความปลอดภัย; ปุ่มต่อใบจองมาจาก `allowed_actions` ของ response ทั้งหมด UI ไม่เขียนกฎสิทธิ์ซ้ำ
- **แก้ชนกัน:** ทุกคำสั่งส่ง `version` ของใบที่หน้าจอเห็น; `VERSION_CONFLICT`/`ILLEGAL_TRANSITION` → แจ้งผู้ใช้ ปิดแผง และโหลดใบใหม่ (หน้าที่ค้างอยู่ไม่เขียนทับของคนอื่น)
- **เวลาในฟอร์ม:** `datetime-local` ไม่มี timezone ตีความเป็นเวลาไทย (+07:00 ไม่มี DST) แปลงที่ `core/time.ts` ที่เดียว
- **ค่าของฟอร์มไม่ใช่ signal:** อย่าใช้ `computed()` อ่าน `control.value` ตรงๆ (จะไม่อัปเดต) ให้ `toSignal(control.valueChanges)`; และ `<form>` ที่ไม่มี `[formGroup]` ไม่มี `ngSubmit` ต้อง `preventDefault` เอง (ทั้งสองเคยเป็นบั๊กจริง มีเทสต์กัน)
- **CSRF:** interceptor ใส่ `X-CSRF-Token` ให้ทุก request ที่ไม่ใช่ GET ไปยัง `/api/v1/` เท่านั้น
- **Session หมดอายุ:** 401 จาก API ใดๆ → ล้างผู้ใช้ แล้วไป `/login?returnUrl=…` (login รับเฉพาะ path ภายในเว็บ ไม่รับ URL ภายนอก)
- **ต้องเปลี่ยนรหัสผ่าน:** guard บังคับไป `/change-password` จนกว่าจะเปลี่ยน
- **เวลา:** API ส่ง UTC; แสดงเป็น Asia/Bangkok ด้วย `bangkokTime` pipe (ใช้ `Intl` เพราะ `DatePipe` รับ IANA zone ไม่ได้) ปีแสดงเป็น พ.ศ.
- **ปฏิทิน:** วันคือวันที่ไทย (`YYYY-MM-DD`) คิดด้วยเลข UTC ล้วนๆ ไม่ใช้ getter ของ timezone เครื่อง; ขอช่วงเต็มตาราง (สูงสุด 6 สัปดาห์ = 42 วัน < 100 วันที่ server อนุญาต) เริ่ม/จบที่เที่ยงคืนไทย; คำตอบของเดือนที่เลื่อนผ่านไปแล้วไม่เขียนทับเดือนปัจจุบัน; ใบจองข้ามวันแสดงทุกวันที่แตะ; ผู้ที่ไม่ใช่ approver/admin เห็นแค่ช่วงเวลา (server ปิดรายละเอียด) และลิงก์ไปใบจองมีเฉพาะ admin เพราะคนอื่นอาจได้ 404
- **ตัวกรองรายการใบจอง:** ค้นหา (`q`), หน่วยงานของผู้จอง (เฉพาะ admin/approver — role อื่นเห็นแต่ของหน่วยงานตัวเองอยู่แล้ว), ช่วงวันเดินทาง, เรียง, สถานะ — สถานะ/เรียง/หน่วยงานมีผลทันที ข้อความและวันที่มีผลเมื่อกดค้นหา; ตัวกรองทุกตัวกลับไปหน้า 1; วันที่เป็นวันไทยแบบรวมวันสุดท้าย แปลงเป็นช่วง `[วันเริ่ม 00:00, วันจบ+1 00:00)` ที่ `filters.ts`; ค่าอยู่ใน query string ของ URL (`?q=&status=&org=&from=&to=&sort=&page=`) โหลดซ้ำหรือส่งลิงก์ได้ ค่าที่ผิดรูปแบบถูกทิ้งไม่ส่งต่อให้ API; วันจบก่อนวันเริ่มแจ้งเตือนและไม่ยิง request
- **หน้า admin ส่งเฉพาะ field ที่เปลี่ยน** (PATCH ต้องมีอย่างน้อย 1 field; ไม่มีการเปลี่ยนก็ไม่ยิง) ล้างอีเมลส่ง `null` ไม่ใช่สตริงว่าง; `DUPLICATE`/`IN_USE`/`SELF_LOCKOUT` มีข้อความไทยเฉพาะ
- **Guard ต้อง `inject()` ก่อน `await` ตัวแรก** ไม่เช่นนั้นได้ NG0203 (มีเทสต์กันไว้)
- **ใบพิมพ์** (`/bookings/:id/print`): พิมพ์ด้วย print CSS อยู่นอก shell จึงไม่มีเมนูติดไป; ใครเห็นใบก็พิมพ์ได้ (server ตัดสินจาก `GET /bookings/{id}`); ชื่อ/หน่วยงานมาจาก snapshot ของใบ ชื่อย่อมาจาก `GET /organizations` (โหลดไม่ได้ก็พิมพ์ได้); สถานะอื่นนอกจาก `assigned`/`completed` มีคำเตือนบนใบ; เบอร์คนขับเป็นเบอร์ปัจจุบันจากโปรไฟล์ (`assignment.driver_mobile`) ไม่ใช่ snapshot; ไม่มีเบอร์ของผู้อนุมัติ/ผู้จัดรถ

## ยังไม่มี

มุมมองปฏิทินแบบสัปดาห์/วัน และกรองตามรถ, ปุ่มเปิดวันในปฏิทินเมื่อมีใบจองเกินช่อง, i18n, UI kit, CI (รวมตรวจว่า `schema.d.ts` ไม่ค้างเวอร์ชัน), e2e test
