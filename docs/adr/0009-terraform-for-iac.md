# ADR-0009: ใช้ Terraform เป็นเครื่องมือ IaC

- **สถานะ (Status):** Accepted (เจ้าของโปรเจคยืนยัน 2026-12-22)
- **วันที่:** 2026-12-22
- **ผู้ตัดสินใจ:** เจ้าของโปรเจค (side project)
- **เกี่ยวข้องกับ:** ADR-0005
- **ระดับ ADR:** กลาง (two-way door ตอนที่ resource ยังน้อย ยิ่งนานยิ่งย้ายแพง)

## บริบท (Context)

ADR-0005 กำหนดให้ stage 1 บน AWS สร้างผ่าน IaC ทั้งหมด แต่เปิดเรื่องเครื่องมือไว้ ต้องเลือกก่อนสร้าง resource แรก ดูแลคนเดียว มี resource ราวหลักสิบ ใช้ AWS อย่างเดียว และตั้งใจ destroy เมื่อเลิกเล่น

## Decision Drivers

1. **คุณค่าการเรียนรู้:** ต้องเห็น VPC, security group, IAM, ALB ทีละชิ้น และความรู้ใช้ต่อที่อื่นได้
2. **เห็นผลก่อนทำ และลบได้สะอาด** (plan / destroy)
3. **ภาระดูแลต่ำ** สำหรับคนเดียว
4. License และ lock-in

## ทางเลือกที่พิจารณา (Considered Options)

### ทางเลือก A: Terraform (HCL)
- **ข้อดี:** เขียน resource ตรงๆ เห็นทุกชิ้น; `plan` บอกสิ่งที่จะเปลี่ยนก่อนทำ; HCL ใช้กับ provider อื่นได้ (Cloudflare, GitHub ฯลฯ); state เก็บใน S3 และ lock ด้วย `use_lockfile` ได้เลย ไม่ต้องมี DynamoDB
- **ข้อเสีย / trade-offs:** ต้องดูแล state เอง และ **state อาจมีความลับ**; เขียนยาวกว่า CDK; HCL เป็นภาษาใหม่ที่ต้องเรียน; ทดสอบ logic ได้น้อยกว่าภาษาโปรแกรมจริง
- **ต้นทุนแฝง:** ต้องสร้าง bucket ของ state ก่อน (ไก่กับไข่); ต้องตามอัปเดต provider
- **License:** BSL 1.1 ไม่ใช่ open source แต่ใช้จัดการ infra ของตัวเองได้ฟรี ข้อห้ามคือเอาไปทำบริการแข่ง
- **Reversibility:** two-way ไป OpenTofu ค่อนข้างง่าย (ตระกูล HCL เดียวกัน); ไป CDK ต้อง import หรือสร้างใหม่
- **เสี่ยงเสียใจใน 2 ปี:** ต่ำ

### ทางเลือก B: OpenTofu (HCL)
- **ข้อดี:** แยกมาจาก Terraform เขียนแทบเหมือนกัน; เป็น open source; lock ด้วย S3 ได้เช่นกัน
- **ข้อเสีย / trade-offs:** เอกสารและตัวอย่างส่วนใหญ่เขียนถึง Terraform; ฟีเจอร์ใหม่ของสองตัวเริ่มต่างกัน ต้องคอยเช็คว่าตัวอย่างใช้ได้ไหม
- **Reversibility:** two-way
- **เสี่ยงเสียใจใน 2 ปี:** ต่ำ

### ทางเลือก C: AWS CDK (TypeScript หรือ Go)
- **ข้อดี:** ใช้ภาษาที่โปรเจคมีอยู่แล้ว; construct ระดับสูงเขียนสั้นกว่ามาก; CloudFormation เก็บ state ให้ ไม่มีไฟล์ state ต้องดูแล
- **ข้อเสีย / trade-offs:** construct ระดับสูง**ซ่อนสิ่งที่ตั้งใจจะเรียน** และค่าเริ่มต้นบางตัวสร้างของที่คิดเงิน (เช่น NAT Gateway ใน `ec2.Vpc`) ต้องรู้ทันแล้วปิด; ตอนพังต้อง debug สองชั้น (CDK และ CloudFormation); stack ที่ rollback ไม่สำเร็จแก้ยาก
- **ต้นทุนแฝง:** ต้อง bootstrap ทุก account/region (S3 bucket, ECR repo และ IAM role 5 ตัว)
- **Reversibility:** ออกจาก CDK ต้อง import เข้าเครื่องมืออื่น; ผูกกับ AWS
- **เสี่ยงเสียใจใน 2 ปี:** กลาง

**เมื่อโหลด x10:** N/A ทุกทางเลือก เพราะ IaC ไม่อยู่ในเส้นทางของ request

## การตัดสินใจ (Decision)

เลือก **A: Terraform** เพราะตอบ driver #1 ชัดที่สุด (เห็นทุก resource และความรู้ใช้ต่อได้กว้าง) และ `plan`/`destroy` ตรงกับวิธีใช้แบบสร้างแล้วลบ A กับ B ใกล้กันมาก ตัดสินที่ปริมาณเอกสารและตัวอย่าง ส่วน license ของ A ไม่กระทบการใช้งานแบบนี้

แนวทาง:

1. โค้ดอยู่ใน `infra/` ของ repo นี้ (ตาม ADR-0004) เขียน resource ตรงๆ ก่อน ไม่ใช้ module สำเร็จรูปใน stage 1 เพราะจะซ่อนรายละเอียดแบบเดียวกับ CDK
2. แยก 2 ส่วน: `infra/bootstrap` (bucket ของ state, budget และภายหลัง OIDC role — สร้างครั้งเดียว ไม่ destroy) และ `infra/stage1` (ที่เหลือทั้งหมด destroy ได้)
3. State ใน S3: เปิด versioning, เข้ารหัส, ปิด public access, `use_lockfile = true`
4. **ห้ามให้รหัส DB ลง state:** สร้างรหัสด้วย ephemeral `random_password` แล้วส่งเข้า RDS (`password_wo`) และ Secrets Manager (`secret_string_wo`) ซึ่งเป็น write-only โดยเก็บใน secret เป็น `DATABASE_URL` ทั้งบรรทัด API จึงไม่ต้องแก้
   - **ไม่ใช้ `manage_master_user_password`:** RDS เปลี่ยนรหัสให้ทุก 7 วันโดยค่าเริ่มต้น แต่ ECS ไม่ส่งค่าใหม่ให้ container ที่รันอยู่ API จะต่อ DB ไม่ได้จนกว่าจะ deploy ใหม่
5. ล็อกเวอร์ชัน Terraform และ provider; commit `.terraform.lock.hcl`; ไม่ commit `*.tfstate` / `*.tfvars` (repo เป็น public)

**ยอมแลก:** โค้ดยาวกว่า CDK และต้องดูแล state เอง

## ผลที่ตามมา (Consequences)

- ✅ **ผลบวก:** เห็นทุก resource และค่าใช้จ่ายของมัน; ลบทั้ง stage ได้ด้วยคำสั่งเดียว
- ⚠️ **ผลลบ / หนี้ที่ก่อ:**
  - `infra/bootstrap` ต้อง apply ครั้งแรกด้วย state ในเครื่อง แล้วค่อยย้ายเข้า S3
  - รหัส DB ไม่เปลี่ยนอัตโนมัติ จะเปลี่ยนต้องเพิ่มเลข `*_wo_version` ของทั้งสองที่พร้อมกันแล้ว deploy API ใหม่
- 🔁 **Revisit triggers:** license ของ Terraform เปลี่ยนจนกระทบการใช้ภายใน (ย้ายไป OpenTofu); โค้ดซ้ำจนคุม HCL ไม่ไหว

## หมายเหตุ / Assumptions

- ตรวจจากเอกสารทางการเมื่อ 2026-12-22: S3 locking และการเลิกใช้ DynamoDB ([Terraform S3 backend](https://developer.hashicorp.com/terraform/language/backend/s3)), [LICENSE](https://github.com/hashicorp/terraform/blob/main/LICENSE), [OpenTofu S3 backend](https://opentofu.org/docs/language/settings/backends/s3/), [CDK bootstrapping](https://docs.aws.amazon.com/cdk/v2/guide/bootstrapping-env.html), [รอบเปลี่ยนรหัสของ RDS](https://docs.aws.amazon.com/AmazonRDS/latest/UserGuide/rds-secrets-manager.html), [secret ใน ECS](https://docs.aws.amazon.com/AmazonECS/latest/developerguide/secrets-envvar-secrets-manager.html)
- พฤติกรรม NAT ของ `ec2.Vpc` และความต่างของฟีเจอร์ Terraform/OpenTofu เขียนจากความรู้ทั่วไป ไม่ได้ตรวจซ้ำรอบนี้
