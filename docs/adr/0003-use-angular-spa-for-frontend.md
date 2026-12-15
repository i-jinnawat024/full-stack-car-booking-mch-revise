# ADR-0003: ใช้ Angular (SPA) เป็น frontend

- **สถานะ (Status):** Proposed
- **วันที่:** 2026-12-14
- **ผู้ตัดสินใจ:** เจ้าของโปรเจค (side project)
- **เกี่ยวข้องกับ:** ADR-0002 (Go backend), ADR-0004 (OpenAPI), ADR-0005 (AWS)
- **ระดับ ADR:** สั้น–กลาง (ย้อนกลับได้ เพราะ backend เป็น REST API ที่ไม่ผูกกับ frontend)

## บริบท (Context)

ระบบเดิมเป็น EJS server-rendered พร้อม CSS/JS เขียนมือใน `Public/` และ vendor FullCalendar ไว้ใน repo หน้าจอเป็นแบบแอปภายในองค์กร: ฟอร์มเยอะ ตารางรายการ ปฏิทิน workflow อนุมัติ อยู่หลัง login ทั้งหมด ไม่ต้องการ SEO

## Decision Drivers

1. **เหมาะกับแอปฟอร์มเยอะ/ภายในองค์กร** (ไม่ต้อง SEO/SSR)
2. **เป้าหมายการเรียนรู้** (framework แบบมีโครงสร้างครบ)
3. **ทำงานคู่กับ API ที่แยกอิสระ** (Go + OpenAPI)
4. **ความเร็วในการทำ UI**

## ทางเลือกที่พิจารณา (Considered Options)

### ทางเลือก A: Angular (standalone components + signals + reactive forms)
- **ข้อดี:** มีโครงสร้างครบในตัว (router, forms, DI, HTTP) ลดการเลือก library; reactive forms เหมาะกับฟอร์มซับซ้อน; TypeScript เป็นค่าเริ่มต้น; FullCalendar มี Angular wrapper
- **ข้อเสีย / trade-offs:** learning curve สูงกว่า React ในช่วงแรก; boilerplate มากกว่า; bundle ใหญ่กว่าถ้าไม่ดูแล
- **เมื่อโหลด x10:** frontend เป็น static บน CDN ไม่ใช่คอขวด
- **ต้นทุนแฝง:** Angular ออกรุ่นใหญ่สม่ำเสมอ ต้องอัปเกรดตามเป็นระยะ
- **Reversibility:** two-way door — เปลี่ยน frontend ได้โดยไม่แตะ backend
- **เสี่ยงเสียใจใน 2 ปี:** ต่ำ

### ทางเลือก B: Next.js (React) + TypeScript
- **ข้อดี:** ecosystem ใหญ่ที่สุด; ทำ UI เร็ว; ตลาดงานกว้าง
- **ข้อเสีย / trade-offs:** feature หลัก (SSR/server actions) ไม่จำเป็นสำหรับงานนี้ และจะซ้อนทับกับ Go backend ทำให้สถาปัตยกรรมสับสนว่า logic อยู่ฝั่งไหน
- **เมื่อโหลด x10:** ถ้า export เป็น static ไม่ต่างจาก A
- **ต้นทุนแฝง:** ต้องตัดสินใจเลือก library เองหลายตัว (form, state, data fetching)
- **Reversibility:** two-way door
- **เสี่ยงเสียใจใน 2 ปี:** ต่ำ

### ทางเลือก C: React + Vite (SPA)
- **ข้อดี:** เบา ยืดหยุ่น
- **ข้อเสีย / trade-offs:** ต้องประกอบ stack เองทั้งหมด
- **Reversibility:** two-way door
- **เสี่ยงเสียใจใน 2 ปี:** ต่ำ

## การตัดสินใจ (Decision)

เลือก **A: Angular SPA** เพราะตรงกับ driver #1 (แอปฟอร์มเยอะ ไม่ต้อง SSR) และ #2 (เรียนรู้ framework ที่มีโครงสร้างครบ) การเลือก Next.js จะนำ server-side runtime ที่ไม่จำเป็นเข้ามาใน stack ที่มี Go backend อยู่แล้ว

**ยอมแลก:** ความเร็วช่วงเริ่มต้นและ ecosystem ที่เล็กกว่า React

## ผลที่ตามมา (Consequences)

- ✅ **ผลบวก:** deploy เป็นไฟล์ static (S3 + CloudFront) ต้นทุนต่ำ; ได้ API client แบบ typed จาก OpenAPI
- ⚠️ **ผลลบ / หนี้ที่ก่อ:**
  - SPA + cookie session → ต้องจัดการ **CSRF** และเลี่ยง CORS ด้วยการให้ frontend กับ API อยู่ **origin เดียวกัน** ผ่าน CloudFront (`/api/*` → ALB) — ดู ADR-0005
  - ต้องตัดสินใจ UI kit (Angular Material / PrimeNG / Tailwind) ตอนเริ่มทำจริง
  - i18n ไทย/อังกฤษและแสดงเวลาเป็น Asia/Bangkok ต้องวางตั้งแต่ต้น
- 🔁 **Revisit triggers:** ถ้าต้องการหน้า public ที่ต้อง SEO; หรือความเจ็บปวดเรื่อง boilerplate เกินคุ้ม

## หมายเหตุ / Assumptions

- สมมุติว่าไม่มีหน้า public ที่ต้องติดอันดับ search
- ยังไม่ตัดสิน UI kit และ library ปฏิทิน (สมมุติว่าใช้ FullCalendar ต่อ)
