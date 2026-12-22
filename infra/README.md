# infra — Terraform

เหตุผลที่ใช้ Terraform: [ADR-0009](../docs/adr/0009-terraform-for-iac.md) · สถาปัตยกรรม: [ADR-0005](../docs/adr/0005-aws-stage-1-ecs-fargate-rds-cloudfront.md) · ค่าใช้จ่าย: [aws-stage-1-cost.md](../docs/aws-stage-1-cost.md)

| โฟลเดอร์ | มีอะไร | destroy ได้ไหม |
|---|---|---|
| `bootstrap/` | S3 bucket เก็บ state, AWS Budgets | ไม่ (สร้างครั้งเดียว) |
| `stage1/` | ระบบทั้งหมด — **ยังไม่ได้เขียน** | ได้ ทุกครั้งที่เลิกเล่น |

repo นี้เป็น public: `terraform.tfvars`, `backend.hcl`, state และไฟล์ plan ถูก git-ignore ไว้ ห้าม commit

## ตรวจโค้ด (ไม่ต้องมีบัญชี AWS)

```bash
cd infra/bootstrap
terraform init -backend=false
terraform fmt -check -recursive
terraform validate
terraform test
```

เปลี่ยนเวอร์ชัน provider เมื่อไร ต้องล็อก hash ให้ครบทุกแพลตฟอร์ม ไม่อย่างนั้น CI (linux_amd64) จะไม่ผ่าน:

```bash
terraform providers lock -platform=linux_amd64 -platform=linux_arm64 -platform=darwin_arm64
```

## สร้าง bootstrap ครั้งแรก

ต้องมี Terraform 1.17 และ login เข้าบัญชี sandbox แล้ว ตรวจก่อนเสมอด้วย `aws sts get-caller-identity` (ถ้าเลขบัญชีไม่ตรงกับ `account_id` Terraform จะหยุดเอง)

1. คัดลอก `terraform.tfvars.example` เป็น `terraform.tfvars` แล้วใส่เลขบัญชีกับอีเมล
2. `terraform init` แล้ว `terraform plan -out=tfplan` อ่านให้ครบว่าจะสร้างอะไร
3. `terraform apply tfplan` — ตอนนี้ state อยู่ในเครื่อง
4. ย้าย state เข้า S3: คัดลอก `backend.tf.example` เป็น `backend.tf` และ `backend.hcl.example` เป็น `backend.hcl` (ใส่ชื่อ bucket จาก output) แล้วรัน `terraform init -migrate-state -backend-config=backend.hcl`
5. `terraform plan` ต้องขึ้นว่าไม่มีอะไรเปลี่ยน แล้วค่อยลบ `terraform.tfstate*` ในเครื่อง และ commit `backend.tf`

งบเป็นแค่การเตือนทางอีเมล **ไม่ได้หยุดค่าใช้จ่ายให้** และตัวเลขมาช้ากว่าการใช้จริงหลายชั่วโมง
