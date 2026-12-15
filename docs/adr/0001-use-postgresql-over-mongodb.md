# ADR-0001: ใช้ PostgreSQL เป็น primary datastore แทน MongoDB

- **สถานะ (Status):** Proposed
- **วันที่:** 2026-12-14
- **ผู้ตัดสินใจ:** เจ้าของโปรเจค (side project)
- **เกี่ยวข้องกับ:** ADR-0005 (AWS stage 1), โปรเจคเดิม `fullstack-car-booking-mch` (Express + EJS + MongoDB)
- **ระดับ ADR:** เต็มรูปแบบ (one-way door)

## บริบท (Context)

ระบบจองรถภายในองค์กร: ผู้ใช้ขอจอง → ผู้อนุมัติ → admin จัดรถ/คนขับ → บันทึกเลขไมล์ → ปิดงาน และมีรายงาน/เอกสาร PDF

โปรเจคเดิมเก็บใน MongoDB (collection `book`, `vehicles`, ...) ปัญหาที่เห็นจาก schema เดิม:

- `vehicle_id`, `user_id`, `driver_id` เป็น `String` ไม่ใช่ reference/foreign key
- `status` เป็นตัวเลข 1–6 ไม่มีนิยามใน DB
- **ไม่มีกลไกใน DB ที่กันการจองรถคันเดียวกันซ้อนช่วงเวลา** (invariant หลักของโดเมน)
- แปลงเวลาเป็น Asia/Bangkok ใน pre-save hook แทนที่จะเก็บเป็นเวลามาตรฐาน

ต้องตัดสินตอนนี้เพราะกำลังเริ่ม repo ใหม่ และ datastore เป็นของที่ย้ายทีหลังแพงที่สุด

## Decision Drivers

1. **ความถูกต้องของ invariant "รถคันเดียวห้ามจองซ้อนเวลา"** ภายใต้การจองพร้อมกัน
2. **Relational integrity + รายงาน** (booking → vehicle / user / driver, ระยะทางรวม, การใช้รถ)
3. **ต้นทุนและภาระ operate บน AWS** (ทีมมีคนเดียว)
4. **คุณค่าด้านการเรียนรู้** (เป็น side project ที่ตั้งใจฝึก system design)

## ทางเลือกที่พิจารณา (Considered Options)

### ทางเลือก A: PostgreSQL (Amazon RDS)
- **ข้อดี:** กัน overlap ได้ใน DB เอง ด้วย exclusion constraint บน `tstzrange` (ต้องเปิด extension `btree_gist`) เช่น
  ```sql
  EXCLUDE USING gist (
    vehicle_id WITH =,
    tstzrange(start_at, end_at) WITH &&
  ) WHERE (status = 'assigned')   -- ชื่อสถานะเป็นตัวอย่าง ดู assumptions
  ```
  เมื่อเกิดการจองพร้อมกัน DB จะปฏิเสธรายการที่สองเอง ไม่ต้องพึ่ง lock ในโค้ด; มี FK, enum/CHECK, transaction ครบ; SQL รายงานตรงไปตรงมา; `timestamptz` จัดการเวลาถูกต้อง
- **ข้อเสีย / trade-offs:** ต้องมีวินัยเรื่อง migration; ต้องคิดว่าสถานะไหน "กินช่วงเวลา" (ยกเลิก/ปฏิเสธต้องไม่บล็อก — จึงใช้ partial `WHERE`); schema เปลี่ยนไม่ยืดหยุ่นเท่า document
- **เมื่อโหลด x10:** ไหวสบายบนเครื่องเดียวสำหรับงานแบบนี้ (booking ต่อชั่วโมงอยู่ในหลักร้อย) คอขวดที่จะมาก่อนคือ **จำนวน connection** (ใช้ pool ใน `pgx`, ถ้าโตขึ้นค่อยพิจารณา RDS Proxy) และ query รายงานที่ชนกับงาน OLTP (แก้ด้วย index/read replica)
- **ต้นทุนแฝง:** RDS เปิดค้างตลอดเวลา (คิดเงินรายชั่วโมงแม้ไม่มีคนใช้); ต้องดู backup/PITR, vacuum/bloat, การอัปเกรด major version
- **Reversibility:** **One-way door** — ย้าย datastore หลักหลังมีข้อมูลจริงแพง
- **เสี่ยงเสียใจใน 2 ปี:** ต่ำ — โดเมนนี้เป็น relational โดยธรรมชาติ

### ทางเลือก B: อยู่กับ MongoDB ต่อ (Atlas หรือ DocumentDB)
- **ข้อดี:** ไม่ต้อง migrate ข้อมูลเก่า; schema ยืดหยุ่น; ทีมคุ้นอยู่แล้ว
- **ข้อเสีย / trade-offs:** unique index แสดง "ช่วงเวลาทับกัน" ไม่ได้ ต้องกันซ้อนด้วย application lock/transaction เอง (ซับซ้อนและพลาดง่าย); ความสัมพันธ์ต้อง denormalize หรือ `$lookup`
- **เมื่อโหลด x10:** scale ได้ แต่ปัญหาไม่ใช่ปริมาณ — คือความถูกต้องของ invariant
- **ต้นทุนแฝง:** DocumentDB บน AWS ไม่ใช่ Mongo เต็มรูปแบบ (พฤติกรรมบางอย่างต่างกัน) และราคาไม่ถูก; Atlas เพิ่ม vendor อีกเจ้า
- **Reversibility:** one-way door เช่นกัน
- **เสี่ยงเสียใจใน 2 ปี:** กลาง–สูง ถ้ารายงานและ workflow ซับซ้อนขึ้น

### ทางเลือก C: MySQL (RDS)
- **ข้อดี:** relational, ecosystem กว้าง
- **ข้อเสีย / trade-offs:** ไม่มี exclusion constraint ต้องกันซ้อนด้วย `SELECT ... FOR UPDATE`/gap lock ในโค้ด ซึ่งกลับไปเป็นปัญหา "กันด้วย application" แบบเดียวกับ B
- **เมื่อโหลด x10:** ไหว
- **ต้นทุนแฝง:** คล้าย A
- **Reversibility:** one-way door
- **เสี่ยงเสียใจใน 2 ปี:** ต่ำ–กลาง

## การตัดสินใจ (Decision)

เลือก **A: PostgreSQL** เพราะ driver #1 (กันจองซ้อนใน DB) เป็นข้อได้เปรียบที่ตัวเลือกอื่นไม่มีแบบ declarative และ driver #2 (relational/รายงาน) ตรงกับโดเมน

**ยอมแลก:** ภาระ migration จาก Mongo (ถ้าจะเก็บข้อมูลเก่า) และความยืดหยุ่นของ schema ที่ลดลง

## ผลที่ตามมา (Consequences)

- ✅ **ผลบวก:** invariant หลักถูกบังคับที่ชั้น DB; รายงานเป็น SQL; เวลาเก็บเป็น `timestamptz` (UTC) แสดงผลเป็น Asia/Bangkok ที่ชั้น UI
- ⚠️ **ผลลบ / หนี้ที่ก่อ:**
  - ต้องมี test กับ Postgres จริง (testcontainers) โดยเฉพาะเคสจองพร้อมกัน — ไม่ mock DB
  - ต้องออกแบบ state machine ของ booking ให้ชัดว่า status ไหนกินช่วงเวลา
  - ถ้าต้องการข้อมูลเก่าจาก Mongo ต้องเขียนสคริปต์ย้ายแยก (ไม่บังคับ — อาจเริ่มใหม่)
- 🔁 **Revisit triggers:** write > หลักพัน TPS ต่อเนื่อง (ไม่น่าเกิดกับโดเมนนี้); หรือโดเมนขยายไปเก็บเอกสารกึ่งโครงสร้างจำนวนมากที่ไม่ใช่ relational

## หมายเหตุ / Assumptions

- สมมุติว่าการจองจองเป็น **ช่วงเวลา** ต่อรถหนึ่งคัน (ไม่มี multi-vehicle booking ใบเดียว) ถ้าไม่ใช่ ต้องออกแบบตารางใหม่
- สรุปกฎธุรกิจจากโค้ดเดิมอยู่ที่ [`docs/business-rules.md`](../business-rules.md) ข้อค้นพบที่กระทบ ADR นี้:
  - **ผู้จองไม่ได้เลือกรถ** รถและคนขับถูกกำหนดตอนผู้จัดรถ "จัดรถ" (status 3 เดิม) ดังนั้นสถานะที่ "กินเวลารถ" คือ `assigned` เป็นหลัก ไม่ใช่ `approved` (ก่อนจัดรถ `vehicle_id` ยังเป็น NULL ซึ่ง exclusion constraint ไม่ถือว่าชนกัน) ตัวอย่าง `WHERE` ด้านบนเป็นชื่อสถานะแบบสมมุติ ต้องปรับตาม state machine ที่ยืนยันแล้ว
  - ระบบเดิม **ไม่มีการกันซ้อนเวลาจริง** มีแค่คำเตือนเมื่อ `start` ตรงกันพอดี จึงไม่มีกฎเดิมให้ยึด กฎ overlap ที่ถูกต้องและ buffer time ยังเป็นคำถามเปิด (ข้อ 5 ใน business-rules)
  - ควรมี exclusion constraint แบบเดียวกันสำหรับ `driver_id` ด้วย (คนขับคนเดียวห้ามถูกจัดซ้อนเวลา)
- สถานะ "ผู้จัดรถไม่อนุมัติ" ของเดิมซ่อนอยู่ใน `status=2` + flag `adminApprove=false` ระบบใหม่ควรเป็นสถานะของตัวเอง (`fleet_rejected`)
