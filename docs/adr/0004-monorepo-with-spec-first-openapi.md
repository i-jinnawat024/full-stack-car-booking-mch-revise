# ADR-0004: ใช้ monorepo และกำหนด API แบบ spec-first ด้วย OpenAPI

- **สถานะ (Status):** Proposed
- **วันที่:** 2026-12-14
- **ผู้ตัดสินใจ:** เจ้าของโปรเจค (side project)
- **เกี่ยวข้องกับ:** ADR-0002, ADR-0003
- **ระดับ ADR:** สั้น (two-way door ย้อนง่าย)

## บริบท (Context)

backend (Go) กับ frontend (Angular) คนละภาษา จึงแชร์ type กันตรงๆ ไม่ได้ ต้องมีแหล่งความจริงเดียวของ API contract คนทำคนเดียว ต้องการให้ build/deploy ไม่ซับซ้อน

## Decision Drivers

1. กัน contract ของสองฝั่งเพี้ยนกัน
2. ลดภาระการดูแล (คนเดียว)
3. ฝึกวิธีทำงานแบบ API-first

## ทางเลือกที่พิจารณา

### A: monorepo + OpenAPI spec-first (`openapi.yaml` เป็นต้นทาง)
- **ข้อดี:** แก้ spec แล้ว generate server stub (`oapi-codegen`) และ client (`ng-openapi-gen`/`openapi-typescript`) ได้ในที่เดียว; PR เดียวแก้ได้ทั้งสองฝั่ง; path filter ใน CI แยก pipeline ได้
- **ข้อเสีย:** ต้องเขียน/ดูแล YAML; โค้ดที่ generate ทำให้ diff ใหญ่ (ต้องตัดสินว่าจะ commit หรือ generate ตอน build)
- **ต้นทุนแฝง:** เครื่องมือ codegen เปลี่ยนเวอร์ชันแล้ว output เปลี่ยน
- **Reversibility:** two-way — เลิกใช้ codegen แล้วเขียน client/handler เองได้

### B: สอง repo แยก
- **ข้อดี:** แยกสิทธิ์/ไลฟ์ไซเคิลชัด
- **ข้อเสีย:** sync contract ลำบากกว่า สำหรับคนเดียวเป็นภาระเปล่า

### C: monorepo + code-first (annotation ใน Go → สร้าง spec)
- **ข้อดี:** ไม่ต้องเขียน YAML
- **ข้อเสีย:** contract ถูกกำหนดโดยโค้ด ไม่ใช่โดยการออกแบบ; ไม่ตรงเป้าหมายฝึก API-first

## การตัดสินใจ (Decision)

เลือก **A** — monorepo โครงนี้:

```
car-booking/
├─ api/            # Go
├─ web/            # Angular
├─ infra/          # IaC (เลือกเครื่องมือใน ADR ถัดไป)
├─ openapi.yaml    # source of truth
└─ docs/adr/
```

CI แยกตาม path: `api/**` → build image + deploy ECS; `web/**` → build + sync S3 + invalidate CloudFront; `openapi.yaml` → trigger ทั้งสอง

**ยอมแลก:** ต้องดูแล spec และ codegen pipeline

## ผลที่ตามมา (Consequences)

- ✅ contract ตรงกันทั้งสองฝั่ง; แก้ API ใน PR เดียว
- ⚠️ ต้องมีขั้นตอน CI ตรวจว่าโค้ดที่ generate ไม่ค้างเวอร์ชัน (diff check)
- 🔁 **Revisit:** ถ้ามีทีมแยกฝั่ง หรือต้องมี client ภายนอกที่ต้อง version API
