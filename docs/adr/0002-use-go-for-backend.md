# ADR-0002: ใช้ Go เป็นภาษาของ backend

- **สถานะ (Status):** Proposed
- **วันที่:** 2026-12-14
- **ผู้ตัดสินใจ:** เจ้าของโปรเจค (side project)
- **เกี่ยวข้องกับ:** ADR-0001 (PostgreSQL), ADR-0004 (OpenAPI), ADR-0005 (AWS)
- **ระดับ ADR:** กลาง (ย้อนกลับได้แต่ต้อง rewrite backend)

## บริบท (Context)

backend เดิมเป็น Node.js (Express) แบบ server-rendered การ revise ครั้งนี้แยก frontend (Angular) ออกจาก backend (REST API) เจ้าของโปรเจคตั้งใจใช้เป็นพื้นที่ฝึก **system design + deploy บน AWS** ไม่ใช่แค่ส่งมอบ feature เร็วที่สุด จึงเปิดให้เลือกภาษาใหม่ได้

## Decision Drivers

1. **เป้าหมายการเรียนรู้** (เรียนภาษาใหม่ + concurrency + การ deploy แบบ container)
2. **ความถูกต้องของโค้ดที่ต้องจัดการ transaction/concurrency** (จองพร้อมกัน, retry, idempotency)
3. **ต้นทุน/ความง่ายในการ deploy** (image เล็ก, memory ต่ำ บน Fargate)
4. **ความเร็วในการทำ feature** (ถ่วงน้ำหนักต่ำกว่า เพราะเป็น side project)

## ทางเลือกที่พิจารณา (Considered Options)

### ทางเลือก A: Go (`chi` + `pgx` + `sqlc`)
- **ข้อดี:** binary เดียว image เล็ก startup เร็ว กิน memory น้อย (ลดต้นทุน Fargate); type-safe; goroutine เหมาะกับ worker/queue ใน stage ถัดไป; stdlib แข็งแรง
- **ข้อเสีย / trade-offs:** boilerplate และ error handling ยาวกว่า TS/Node; ecosystem ฝั่ง "business app" (admin, ORM, PDF) น้อยกว่า; **ไม่แชร์ type กับ frontend** (แก้ด้วย OpenAPI — ADR-0004)
- **เมื่อโหลด x10:** backend ไม่ใช่คอขวด คอขวดจะเป็น DB/connection pool
- **ต้นทุนแฝง:** learning curve; **PDF ภาษาไทย** — ผมเข้าใจว่า library PDF แบบ pure Go จัดสระ/วรรณยุกต์ไทยซ้อนได้ไม่ดี (ยังไม่ได้ทดสอบ) อาจต้องใช้ headless Chrome (`chromedp`) ซึ่งเพิ่มขนาด image และภาระ operate
- **Reversibility:** two-way door แบบแพง — เขียน backend ใหม่ได้ แต่ถ้ามี test ระดับ API + OpenAPI contract การย้ายภาษาจะถูกลง
- **เสี่ยงเสียใจใน 2 ปี:** ต่ำ ถ้าเป้าหมายยังเป็นการเรียนรู้; กลาง ถ้าเป้าหมายเปลี่ยนเป็น "ส่ง feature เร็ว" ต่อเนื่อง

### ทางเลือก B: Node.js + TypeScript (NestJS หรือ Hono)
- **ข้อดี:** ต่อยอดจากความรู้เดิม; ภาษาเดียวกับ Angular; ecosystem PDF/จัดการไฟล์ครบ; ทำ feature เร็วที่สุด
- **ข้อเสีย / trade-offs:** ไม่ได้เรียนอะไรใหม่เชิง backend; image/memory ใหญ่กว่า Go; concurrency model ต้องระวังเอง
- **เมื่อโหลด x10:** ไหวสำหรับงาน I/O-bound แบบนี้
- **ต้นทุนแฝง:** dependency churn ของ npm; ต้องดูแล runtime version
- **Reversibility:** เหมือน A
- **เสี่ยงเสียใจใน 2 ปี:** ต่ำในแง่เทคนิค แต่ไม่ตอบเป้าหมายการเรียนรู้

### ทางเลือก C: Java/Kotlin (Spring Boot)
- **ข้อดี:** ecosystem องค์กรครบ (security, validation, PDF), เป็นที่ต้องการในตลาด
- **ข้อเสีย / trade-offs:** หนักที่สุดสำหรับโปรเจคเล็ก; memory/cold start สูงกว่า ต้นทุน Fargate สูงกว่า
- **เมื่อโหลด x10:** ไหว
- **ต้นทุนแฝง:** learning curve ของ Spring + JVM tuning
- **Reversibility:** เหมือน A
- **เสี่ยงเสียใจใน 2 ปี:** ต่ำ แต่ over-engineered สำหรับขนาดงาน

## การตัดสินใจ (Decision)

เลือก **A: Go** เพราะตอบ driver #1 (เรียนรู้) และ #3 (ต้นทุน deploy) ได้ดีที่สุด และ concurrency model เหมาะกับ stage 3 (worker/queue)

**ยอมแลก:** ความเร็วในการทำ feature และความสะดวกเรื่อง PDF/ecosystem

## ผลที่ตามมา (Consequences)

- ✅ **ผลบวก:** image เล็ก ต้นทุนต่ำ; ฝึก Go + SQL จริง (ไม่ซ่อนหลัง ORM หนัก)
- ⚠️ **ผลลบ / หนี้ที่ก่อ:**
  - ต้องทำ **spike PDF ภาษาไทย (Kanit) ก่อนลงมือ feature เอกสาร** — ถ้า pure Go ไม่ผ่านให้ใช้ `chromedp` หรือพิมพ์จาก Angular ด้วย print CSS (ตัดสินใจแยกเป็น ADR ภายหลัง)
  - ไม่มี shared types → พึ่ง OpenAPI codegen
- 🔁 **Revisit triggers:** ถ้าเกิน 2–3 feature ติดต่อกันที่ต้องเสียเวลากับ boilerplate/ecosystem มากกว่าตัว logic; หรือเป้าหมายโปรเจคเปลี่ยนเป็นใช้งานจริงกับผู้ใช้จำนวนมาก

## หมายเหตุ / Assumptions

- ข้อย่อยที่ **ยังไม่ตัดสิน** (จะแยก ADR เมื่อถึงเวลา): `sqlc` vs ORM, ตัว migrate (`goose`/`atlas`), รูปแบบ auth (session cookie ใน Postgres เป็นแนวโน้ม), วิธีทำ PDF
- สมมุติว่ามีผู้ใช้หลักสิบถึงหลักร้อย ไม่ใช่หลักแสน
