# ADR-0005: Deploy stage 1 บน AWS ด้วย ECS Fargate + RDS PostgreSQL + S3/CloudFront

- **สถานะ (Status):** Proposed
- **วันที่:** 2026-12-14
- **ผู้ตัดสินใจ:** เจ้าของโปรเจค (side project)
- **เกี่ยวข้องกับ:** ADR-0001, ADR-0002, ADR-0003, ADR-0004
- **ระดับ ADR:** กลาง (two-way door ถ้าทุกอย่างเป็น IaC)

## บริบท (Context)

ต้องการ deploy ระบบขึ้น AWS โดยมีเป้าหมายคู่กัน: (1) ใช้งานได้จริง (2) **ฝึก system design/infra** แบบค่อยๆ ต่อยอดเป็น stage (stage 1 = ขึ้นให้ได้, 2 = reliability, 3 = async, 4 = scale) ผู้ใช้จริงมีน้อย (สมมุติหลักสิบถึงหลักร้อย) ดังนั้น stage ที่สูงกว่า 1 เป็นการ "ฝึก" ไม่ใช่ความจำเป็นของ workload

## Decision Drivers

1. **คุณค่าการเรียนรู้** (VPC, container orchestration, LB, managed DB, IaC)
2. **ต้นทุนรายเดือนต้องควบคุมได้** (side project จ่ายเอง)
3. **ภาระ operate ต่ำ** (คนเดียว)
4. **ต่อยอดไป stage 2–4 ได้โดยไม่ต้องรื้อ**

## ทางเลือกที่พิจารณา (Considered Options)

### ทางเลือก A: ECS Fargate + ALB + RDS PostgreSQL + S3/CloudFront
```
 ผู้ใช้ ──► Route53 ──► CloudFront ─┬─ (default)  ─► S3  (Angular build)
                                    └─ /api/*     ─► ALB ─► ECS Fargate (Go)
                                                               │
                                                               ▼
                                                         RDS PostgreSQL
                                                       (private subnet)
 เสริม: ECR (image) · Secrets Manager (DB cred) · CloudWatch (log/alarm) · ACM (TLS)
```
- **ข้อดี:** ฝึกครบ (network, LB, container, DB); ไม่ต้องดูแล server; ต่อยอด stage 2 (Multi-AZ, autoscaling) และ stage 3 (SQS + worker เป็น ECS service อีกตัว) ได้ตรงๆ; CloudFront ทำให้ frontend + API อยู่ origin เดียว ตัดปัญหา CORS และใช้ cookie `SameSite` ได้
- **ข้อเสีย / trade-offs:** ชิ้นส่วนเยอะที่สุดในบรรดาทางเลือก; มีค่าใช้จ่ายคงที่รายชั่วโมง
- **เมื่อโหลด x10:** ECS เพิ่ม task ได้; จุดที่พังก่อนคือ **RDS single instance** (CPU/connection) ซึ่งเป็น SPOF ใน stage 1 → แก้ใน stage 2
- **ต้นทุนแฝง:** ของที่คิดเงินแม้ไม่มีผู้ใช้ — **ALB**, **RDS**, task ที่เปิดค้าง, และ **NAT Gateway** (ถ้าใช้) ซึ่งมักแพงที่สุดสำหรับระบบเล็ก; log ใน CloudWatch โตตามเวลา (ตรวจราคาจริงใน AWS Pricing Calculator ก่อนสร้าง)
- **Reversibility:** two-way door ถ้าทุกอย่างอยู่ใน IaC (destroy/สร้างใหม่ได้)
- **เสี่ยงเสียใจใน 2 ปี:** ต่ำ

### ทางเลือก B: AWS App Runner + RDS
- **ข้อดี:** ง่ายกว่า A มาก (ไม่ต้องจัดการ ALB/cluster เอง)
- **ข้อเสีย / trade-offs:** ฝึกน้อยกว่า; ควบคุม network ได้น้อยกว่า; การต่อ RDS ใน VPC ต้องตั้ง VPC connector
- **ต้นทุนแฝง:** ถ้าโตเกินขอบเขตที่ service รองรับ ต้องย้ายไป ECS อยู่ดี
- **Reversibility:** two-way
- **เสี่ยงเสียใจใน 2 ปี:** กลาง (ฝึกไม่ถึงเป้าหมาย)

### ทางเลือก C: EC2 เครื่องเดียว + docker compose (Go + Postgres ในเครื่อง)
- **ข้อดี:** ถูกที่สุด เข้าใจง่าย
- **ข้อเสีย / trade-offs:** ไม่ได้ฝึก managed services; DB บนเครื่องเดียวกัน = backup/patch ต้องดูแลเอง; ไม่มี path ไป stage 2 โดยธรรมชาติ
- **Reversibility:** two-way
- **เสี่ยงเสียใจใน 2 ปี:** กลาง (ต้องรื้อเมื่อฝึก stage ถัดไป)

### ทางเลือก D: Lambda (Go) + API Gateway + RDS
- **ข้อดี:** จ่ายตามใช้งาน; ฝึก serverless
- **ข้อเสีย / trade-offs:** Lambda + RDS มีประเด็นเรื่อง connection (ต้องใช้ RDS Proxy ซึ่งมีค่าใช้จ่าย); เปลี่ยนรูปแบบการ deploy/พัฒนาจาก container
- **Reversibility:** two-way
- **เสี่ยงเสียใจใน 2 ปี:** กลาง

## การตัดสินใจ (Decision)

เลือก **A** เพราะตอบ driver #1 และ #4 ได้ชัดที่สุด โดยคุมต้นทุนด้วยรายละเอียดเหล่านี้:

1. **Network:** VPC 2 AZ; **ALB เป็นแบบ internal อยู่ private subnet** ให้ CloudFront เข้าถึงผ่าน VPC origin (แก้ 2026-12-22, เหตุผลใน [`../aws-stage-1-cost.md`](../aws-stage-1-cost.md)); **Fargate task อยู่ public subnet** (public IP) โดย security group เปิดรับ inbound เฉพาะจาก ALB; **RDS อยู่ private subnet** ไม่เปิด public — **ไม่ใช้ NAT Gateway** ใน stage 1 (ยอมแลกเรื่อง task มี public IP โดย inbound ถูกปิด)
2. **RDS:** instance ขนาดเล็ก, single-AZ, เปิด automated backup + PITR
3. **Secrets:** Secrets Manager สำหรับ DB credential; ไม่ฝังใน image/env ใน repo
4. **Migration:** รันเป็น **one-off ECS task** ก่อน deploy ไม่ใช่ตอน app start (กันหลาย task ชนกัน)
5. **CI/CD:** GitHub Actions + **OIDC** assume role (ไม่เก็บ AWS access key ใน secret)
6. **IaC:** ทุกอย่างผ่าน IaC; ใช้ Terraform (ADR-0009)
7. **Region:** ใกล้ผู้ใช้ในไทย (เช่น `ap-southeast-1`; ตรวจว่า region ใกล้กว่าที่รองรับบริการและราคาที่ต้องการหรือไม่ก่อนเลือกจริง)
8. **Guardrails:** ตั้ง **AWS Budgets alert** ก่อนสร้าง resource ใดๆ; ใช้บัญชี sandbox แยก; destroy เมื่อเลิกเล่น

**ยอมแลก:** ความเรียบง่ายและต้นทุนต่ำสุด (เทียบกับ B/C) เพื่อแลกกับการฝึกสถาปัตยกรรมที่ต่อยอดได้

## ผลที่ตามมา (Consequences)

- ✅ **ผลบวก:** origin เดียว (CloudFront) → ไม่มี CORS; ต่อยอด stage 2–4 ได้; ทุกอย่าง reproducible
- ⚠️ **ผลลบ / หนี้ที่ก่อ:**
  - RDS single-AZ = SPOF (ยอมรับใน stage 1 จนกว่าจะทำ stage 2)
  - task มี public IP (ลดความเสี่ยงด้วย SG; ทบทวนใน stage 2 ว่าจะย้ายเข้า private + VPC endpoints หรือไม่ โดยชั่งกับค่าใช้จ่าย)
  - ต้องตั้ง log retention ไม่ให้ CloudWatch โตไม่จำกัด
- 🔁 **Revisit triggers:**
  - เมื่อมีผู้ใช้จริงที่รับ downtime ไม่ได้ → stage 2 (Multi-AZ, ≥2 task)
  - เมื่อมีงาน async (PDF, แจ้งเตือน) → stage 3 (SQS + worker) พร้อม ADR ใหม่
  - เมื่อบิลรายเดือนเกินงบที่ตั้งไว้ → พิจารณา B/C

## หมายเหตุ / Assumptions

- ตรวจราคาแล้วเมื่อ 2026-12-22 → [`../aws-stage-1-cost.md`](../aws-stage-1-cost.md) (≈ 52 USD/เดือน ถ้าเปิดตลอด); ยังต้องตั้งงบก่อนสร้าง
- สมมุติว่ายอมรับ downtime สั้นๆ ระหว่างอัปเดต/ล่มของ AZ เดียวใน stage 1
- ประเด็นเปิดที่ต้องเขียน ADR เพิ่ม: ~~Terraform vs CDK~~ (ADR-0009), รูปแบบ auth/session, วิธีทำ PDF ภาษาไทย, การเก็บไฟล์อัปโหลด (S3 presigned URL)
