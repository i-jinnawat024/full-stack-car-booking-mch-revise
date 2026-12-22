# ประมาณการค่าใช้จ่าย AWS stage 1

ราคา on-demand ของ Singapore (`ap-southeast-1`) จาก price list ทางการของ AWS ดึงเมื่อ 22 ธ.ค. 2026 หน่วยเป็น USD **ยังไม่รวมภาษี** คิดเดือนละ 730 ชั่วโมง

| รายการ | ราคาต่อหน่วย | ต่อเดือน |
|---|---|---:|
| RDS PostgreSQL `db.t4g.micro` single-AZ | 0.025 / ชม. | 18.25 |
| RDS storage gp3 20 GB | 0.138 / GB-เดือน | 2.76 |
| ALB | 0.0252 / ชม. | 18.40 |
| Fargate ARM 0.25 vCPU + 0.5 GB × 1 task | 0.04045 / vCPU-ชม., 0.00442 / GB-ชม. | 9.00 |
| Public IPv4 ของ task × 1 | 0.005 / ชม. | 3.65 |
| Secrets Manager × 1 | 0.40 / secret | 0.40 |
| **รวมส่วนคงที่** (ALB ภายใน + VPC origin) | | **≈ 52** |
| ถ้าใช้ ALB แบบ public ตามร่างแรกของ ADR-0005: public IPv4 เพิ่ม 2 | 0.005 / ชม. ต่อ IP | +7.30 (≈ 60) |

ส่วนที่ขึ้นกับการใช้ (น่าจะรวมไม่กี่ดอลลาร์ที่ผู้ใช้หลักสิบ แต่ยังไม่ได้วัดจริง): log เข้า CloudWatch 0.70 / GB, ECR 0.10 / GB-เดือน, alarm 0.10 / ตัว, ALB LCU 0.008 / LCU-ชม., S3, CloudFront

**ตั้งงบที่ 60 USD/เดือน** เตือนที่ 50% / 80% / 100% (AWS Budgets แจ้งเตือนฟรี) งบเป็นแค่การเตือน **ไม่ได้หยุดการใช้งานให้**

## เปิดเฉพาะตอนเล่น

ส่วนที่คิดตามเวลารวมกันราว 0.068 USD/ชม. (≈ 1.6 USD/วัน, 8 ชม. ≈ 0.54 USD) ถ้า `terraform destroy` ทุกครั้งที่เลิกเล่น ค่าใช้จ่ายจะเหลือหลักไม่กี่ดอลลาร์ต่อเดือน แลกกับข้อมูลใน DB ที่หายไป (เก็บ snapshot ได้) และเวลาสร้างใหม่ทุกครั้ง

## ทำไม ALB อยู่ภายในหลัง CloudFront VPC origin

เจ้าของโปรเจคยืนยันแล้ว 2026-12-22 ร่างแรกของ ADR-0005 วาง ALB แบบ public หลัง CloudFront ซึ่งมีสองปัญหา

- ใบรับรอง TLS ออกให้โดเมนของ ALB (`*.elb.amazonaws.com`) ไม่ได้ ถ้าไม่มีโดเมนของตัวเอง ช่วง CloudFront → ALB จะต้องเป็น HTTP ผ่าน endpoint สาธารณะ ซึ่งมี session cookie วิ่งอยู่
- ใครรู้ที่อยู่ ALB ก็ยิงตรงได้ ข้าม CloudFront และปลอม `X-Forwarded-For` จนตัวจำกัดการลองรหัสตาม IP เพี้ยน (`TRUSTED_PROXY_HOPS=2` สมมติว่าผ่าน CloudFront เสมอ)

[VPC origin](https://docs.aws.amazon.com/AmazonCloudFront/latest/DeveloperGuide/private-content-vpc-origins.html) ให้ CloudFront เข้าถึง ALB ใน private subnet ได้ แก้ทั้งสองข้อและตัดค่า public IPv4 ของ ALB ออก VPC ยังต้องมี internet gateway และต้องใช้ CloudFront แบบจ่ายตามใช้ เพราะแผนเหมาจ่าย Free/Pro ไม่รวมฟีเจอร์นี้

## ยังไม่ได้ตรวจ

- โควตาฟรีรายเดือนของ CloudFront แบบจ่ายตามใช้ และค่าใช้จ่ายเฉพาะของ VPC origin (หน้าเอกสารไม่ได้ระบุว่ามี)
- เครดิตของบัญชีใหม่: หน้า [AWS Free Tier](https://aws.amazon.com/free/) บอกว่าให้ 100 USD และรับเพิ่มได้อีกสูงสุด 100 USD แต่ยังไม่รู้ว่าบัญชีที่จะใช้มีสิทธิ์ไหม และ free plan จำกัดบริการบางส่วน
