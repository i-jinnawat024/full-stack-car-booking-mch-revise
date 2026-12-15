# api/db

- [`migrations/`](migrations): schema PostgreSQL เป็นไฟล์ `NNNN_name.sql` เรียงเลข (`0001_init.sql` = schema ตั้งต้นทั้งก้อน) รันด้วย `cmd/migrate` — กติกาและเหตุผลดู [ADR-0007](../../docs/adr/0007-in-house-sql-migration-runner.md); แก้ไฟล์ที่ถูก apply แล้วไม่ได้ ให้เพิ่มไฟล์ใหม่
- [`tests/`](tests): ชุดทดสอบ constraint/trigger กับ Postgres จริง

## รันทดสอบ

ต้องมี Docker ผลคือ container ชั่วคราว (`--rm`) ที่ไม่แตะฐานข้อมูลอื่น

```bash
api/db/tests/run.sh
```

แต่ละเทสต์ยืนยันทั้ง SQLSTATE และ**ข้อความ/ชื่อ constraint ที่ล้ม** เพื่อกันกรณีล้มด้วยเหตุผลอื่นโดยบังเอิญ
ลอง mutation ได้ด้วย `SCHEMA=/path/to/modified.sql api/db/tests/run.sh` (ไฟล์เดียวแทนทั้งชุด) (ถอด constraint ออกแล้วเทสต์ต้องล้ม)

## DB บังคับอะไร / API ต้องทำอะไร

| DB บังคับ (ข้ามไม่ได้) | API ต้องทำเอง |
|---|---|
| รถ/คนขับห้ามซ้อนเวลา (ใบ `assigned`) — `ex_vehicle_no_overlap`, `ex_driver_no_overlap` (ช่วง `[)` ต่อกันพอดีได้) | ตรวจ **ใคร (role) ทำ transition ไหนได้** |
| transition ที่ถูกต้องเท่านั้น (ตาราง `booking_status_transitions`) | ตอบ 409 เมื่อชน constraint ซ้อนเวลา (SQLSTATE `23P01`) |
| ห้ามอนุมัติตัวเอง, ต้องมีผู้อนุมัติเมื่อ `approved`+ | จองล่วงหน้าขั้นต่ำ (`app_settings`), เริ่มไม่อยู่ในอดีต |
| รถ+คนขับมีครบ/ไม่มี และมีเฉพาะ `assigned`/`completed` (ยกเลิก = เคลียร์ใน UPDATE เดียว) | หน่วยงานที่หัวหน้าเห็น (`requester_org_id`), กรณีหัวหน้าจองเอง |
| ผู้โดยสาร ≤ ที่นั่ง, รถต้อง `available` | เขียน `booking_events` ใน transaction เดียวกับการเปลี่ยนสถานะ |
| แก้รายละเอียดได้เฉพาะ `pending_approval`/`fleet_rejected` | ตั้ง `km_start_expected` จาก `vehicles.last_odometer` ตอนปิดงาน |
| ยกเลิกได้ก่อน `start_at` เท่านั้น | optimistic concurrency: `UPDATE ... WHERE id=$1 AND version=$2` (ถ้า 0 แถว = ตอบ 409) |
| เลขไมล์: จบ > เริ่ม, แก้ค่าเริ่มต้องมีเหตุผล, ปิดงานแล้ว `last_odometer` อัปเดตอัตโนมัติ | hash รหัสผ่าน (argon2id), session |
| ปฏิเสธต้องมีหมายเหตุ (`booking_events`) | |

## ข้อควรรู้

- `rejected → approved` **ยังไม่อนุญาต** (เดิมทำได้ ยังไม่ได้ตัดสินใจ) เปิดได้ด้วย `INSERT INTO booking_status_transitions VALUES ('rejected','approved')`
- ใบ `completed` ไม่กินเวลารถ/คนขับอีก (exclusion ใช้เฉพาะ `assigned`)
- เลขใบจอง (`next_booking_no()`) ถือ row lock ถึง commit — insert พร้อมกันจะเรียงคิว ไม่มีช่องว่างเลข พอสำหรับปริมาณงานนี้
- ยังไม่มีตารางคลังเอกสาร/คู่มือ (รอเรื่องเก็บไฟล์บน S3)
