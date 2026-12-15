# ADR-0008: Frontend ใช้ type จาก OpenAPI (openapi-typescript) + เรียก API ด้วยโค้ดบางๆ ที่เขียนเอง

- **สถานะ (Status):** Proposed
- **วันที่:** 2026-12-15
- **ผู้ตัดสินใจ:** เจ้าของโปรเจค (side project)
- **เกี่ยวข้องกับ:** ADR-0003 (Angular), ADR-0004 (OpenAPI spec-first)
- **ระดับ ADR:** สั้น (two-way door: เปลี่ยนไปใช้ client generator เต็มตัวทีหลังได้โดยไม่แตะ backend)

## บริบท (Context)

ADR-0004 กำหนดให้ `openapi.yaml` เป็นแหล่งความจริงเดียว และให้ generate client ฝั่ง Angular ได้ แต่ยังไม่เลือกเครื่องมือ ต้องเลือกก่อนเขียนหน้าแรก เพราะวิธีเรียก API กำหนดรูปของโค้ดทั้ง frontend

## Decision Drivers

1. **type ของ request/response ต้องมาจาก spec** ไม่เขียนซ้ำด้วยมือ (กัน contract เพี้ยน)
2. **ใช้ `HttpClient` + interceptor ของ Angular ตามปกติ** (CSRF header, แปลง error, redirect เมื่อ session หมด อยู่ที่เดียว)
3. **ภาระดูแลต่ำ** (คนเดียว) และ diff ที่ generate ต้องอ่านรู้เรื่อง

## ทางเลือกที่พิจารณา

### A: `openapi-typescript` — generate เฉพาะ type (`schema.d.ts`) แล้วเรียก `HttpClient` เอง
- **ข้อดี:** ไม่มีโค้ด runtime ที่ generate; ไม่มี dependency ใน bundle; ใช้ `HttpClient` ได้ตรงๆ; ไฟล์เดียว อ่าน diff ง่าย
- **ข้อเสีย:** ไม่มีการันตีว่า URL/method/query ที่เขียนมือตรงกับ spec (type ครอบเฉพาะรูปข้อมูล) ต้องมีเทสต์; ต้องเขียน wrapper เอง
- **เมื่อโหลด x10 / ต้นทุนแฝง:** N/A (เครื่องมือ build-time)
- **Reversibility:** two-way — เปลี่ยนเป็น B ทีหลังได้ทีละ endpoint

### B: `ng-openapi-gen` (generate service + model ครบ)
- **ข้อดี:** ได้ service ต่อ operation, URL/method ตรง spec โดยอัตโนมัติ
- **ข้อเสีย:** โค้ด generate จำนวนมากใน repo; รูปแบบ service ถูกกำหนดโดย generator; อัปเกรดเวอร์ชันแล้ว diff ใหญ่

### C: เขียน type เองทั้งหมด
- **ข้อเสีย:** ขัดกับ driver #1 โดยตรง

## การตัดสินใจ (Decision)

เลือก **A**: `web/src/app/api/schema.d.ts` generate จาก `../openapi.yaml` ด้วย `npm run api:types` และ commit ไว้; ชื่อที่ใช้จริงอยู่ใน `api/types.ts` (alias) ที่เดียว; การเรียก API ทำผ่าน `HttpClient` ในแต่ละ feature

**ยอมแลก:** URL/query ที่เขียนมือไม่ถูกตรวจกับ spec ตอน compile (type ตรวจเฉพาะรูปข้อมูล)

## ผลที่ตามมา (Consequences)

- ✅ แก้ spec แล้ว `npm run api:types` → compile error ชี้จุดที่ต้องแก้ทันที
- ⚠️ `openapi-typescript@7` ประกาศ peer `typescript@^5` แต่ Angular 22 ใช้ TypeScript 6 จึง **ไม่ติดตั้งเป็น devDependency** (npm ปฏิเสธด้วย ERESOLVE) ใช้ `npx openapi-typescript@7.13.0` แบบปักเวอร์ชันแทน ซึ่งต้องดาวน์โหลดจาก npm ตอนรันครั้งแรก ผลลัพธ์เป็น type ล้วนจึงไม่กระทบ runtime
- ⚠️ ยังไม่มีขั้นตอน CI ตรวจว่า `schema.d.ts` ไม่ค้างเวอร์ชัน (ADR-0004 ระบุไว้) ต้องเพิ่มตอนทำ CI
- 🔁 **Revisit:** เมื่อ endpoint ที่ frontend เรียกเกินราว 30 ตัว หรือเริ่มพลาดเพราะ URL/query ไม่ตรง spec → พิจารณา B; หรือเมื่อ `openapi-typescript` รองรับ TypeScript 6

## หมายเหตุ / Assumptions

- สมมุติว่า `openapi.yaml` (3.0.3) ผ่าน `openapi-typescript` ได้โดยไม่ต้องแก้ (ทดสอบแล้ว ได้ไฟล์ ~2,000 บรรทัด)
- ยังไม่เลือก UI kit (ADR-0003 เปิดไว้): ตอนนี้ใช้ SCSS ธรรมดา และ i18n มีเฉพาะภาษาไทยในเทมเพลต
