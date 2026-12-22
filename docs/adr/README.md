# Architecture Decision Records

| # | การตัดสินใจ | สถานะ |
|---|---|---|
| [0001](0001-use-postgresql-over-mongodb.md) | ใช้ PostgreSQL แทน MongoDB | Proposed |
| [0002](0002-use-go-for-backend.md) | ใช้ Go เป็น backend | Proposed |
| [0003](0003-use-angular-spa-for-frontend.md) | ใช้ Angular SPA เป็น frontend | Proposed |
| [0004](0004-monorepo-with-spec-first-openapi.md) | monorepo + OpenAPI spec-first | Proposed |
| [0005](0005-aws-stage-1-ecs-fargate-rds-cloudfront.md) | AWS stage 1: ECS Fargate + RDS + S3/CloudFront | Proposed |
| [0006](0006-session-cookie-auth-in-postgres.md) | session cookie (เก็บใน Postgres) แทน JWT | Proposed |
| [0007](0007-in-house-sql-migration-runner.md) | ตัวรัน migration ที่เขียนเอง (SQL ล้วน, forward-only) | Proposed |
| [0008](0008-frontend-api-types-from-openapi.md) | Frontend ใช้ type จาก OpenAPI (openapi-typescript) + เรียก API ด้วย `HttpClient` | Proposed |
| [0009](0009-terraform-for-iac.md) | ใช้ Terraform เป็นเครื่องมือ IaC | Accepted |

## ประเด็นที่ยังเปิดอยู่ (ต้องเขียน ADR เมื่อถึงเวลา)

- UI kit ของ frontend (Angular Material / PrimeNG / Tailwind) และ i18n ไทย/อังกฤษ — ตอนนี้ใช้ SCSS ธรรมดา ภาษาไทยอย่างเดียว
- RBAC: กฎสิทธิ์ของแต่ละ role อยู่ใน `booking/policy.go` แล้ว (ยังไม่มี ADR แยก)
- วิธีทำ PDF ภาษาไทย — **เลื่อนออกไป**: ตัดสินใจแล้วให้ใบพิมพ์ใช้ print CSS จาก Angular ก่อน (business-rules ข้อ 13) จะกลับมา spike font Kanit ใน Go ก็ต่อเมื่อจำเป็นต้องมีไฟล์ PDF จาก server
- การเก็บไฟล์อัปโหลด (S3 presigned URL)
- `sqlc` vs ORM (เครื่องมือ migration ตัดสินแล้ว → ADR-0007)
- Stage 2 (reliability), Stage 3 (SQS + worker + outbox), Stage 4 (cache/read replica)

## ลำดับที่แนะนำก่อนเขียนโค้ด

1. ~~สรุปกฎธุรกิจจากโปรเจคเดิม~~ ทำแล้ว → [`../business-rules.md`](../business-rules.md) เหลือให้เจ้าของตอบคำถามเปิดท้ายเอกสาร (ข้อ 12) แล้วยืนยัน state machine
2. ~~schema Postgres + constraint กันจองซ้อน~~ ทำแล้ว → [`../../api/db/`](../../api/db/README.md) (ทดสอบกับ Postgres จริงแล้ว; ตอนนี้เป็น migration ดู ADR-0007) และ [`openapi.yaml`](../../openapi.yaml) (ฉบับร่าง ตรวจความสอดคล้องกับ schema.sql แล้ว)
3. ~~Spike PDF ภาษาไทย~~ เลื่อน (ใช้ print CSS ก่อน)
4. ตั้ง AWS Budgets + บัญชี sandbox ก่อนสร้าง infra

> หมายเหตุ: แต่ละฉบับเป็น **Proposed** จนกว่าเจ้าของโปรเจคอ่านแล้วยืนยัน ค่อยเปลี่ยนเป็น Accepted (เมื่อ Accepted แล้วห้ามแก้เนื้อหา ให้เขียนฉบับใหม่ supersede)
