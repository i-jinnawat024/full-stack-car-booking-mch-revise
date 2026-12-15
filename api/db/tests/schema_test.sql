-- ทดสอบ constraint/trigger ของ migration ทั้งชุด (db/migrations) กับ Postgres จริง
-- รันบนฐานข้อมูลว่างที่ apply migration แล้ว: ดู run.sh
-- ล้มเหลวข้อไหนจะ RAISE EXCEPTION และหยุดทันที (ON_ERROR_STOP)

\set ON_ERROR_STOP on

-- ---------- helpers ----------
CREATE FUNCTION pg_temp.expect_error(label text, stmt text, expected_state text, must_contain text)
RETURNS void LANGUAGE plpgsql AS $$
BEGIN
  BEGIN
    EXECUTE stmt;
  EXCEPTION WHEN OTHERS THEN
    IF SQLSTATE = expected_state AND position(must_contain IN SQLERRM) > 0 THEN
      RAISE NOTICE 'PASS  %', label;
      RETURN;
    END IF;
    RAISE EXCEPTION 'FAIL  %: expected SQLSTATE % containing "%", got % (%)',
      label, expected_state, must_contain, SQLSTATE, SQLERRM;
  END;
  RAISE EXCEPTION 'FAIL  %: expected SQLSTATE % but the statement succeeded', label, expected_state;
END $$;

CREATE FUNCTION pg_temp.ok(label text, stmt text) RETURNS void LANGUAGE plpgsql AS $$
BEGIN
  BEGIN
    EXECUTE stmt;
  EXCEPTION WHEN OTHERS THEN
    RAISE EXCEPTION 'FAIL  %: unexpected error % (%)', label, SQLSTATE, SQLERRM;
  END;
  RAISE NOTICE 'PASS  %', label;
END $$;

CREATE FUNCTION pg_temp.assert(label text, cond boolean) RETURNS void LANGUAGE plpgsql AS $$
BEGIN
  IF cond IS NOT TRUE THEN RAISE EXCEPTION 'FAIL  %', label; END IF;
  RAISE NOTICE 'PASS  %', label;
END $$;

-- เวลาในอนาคต: t(0) = 10 วันข้างหน้า 00:00 (Asia/Bangkok), t(n) = +n ชั่วโมง
CREATE FUNCTION pg_temp.t(h int) RETURNS timestamptz LANGUAGE sql AS $$
  SELECT date_trunc('day', now() AT TIME ZONE 'Asia/Bangkok') AT TIME ZONE 'Asia/Bangkok'
         + interval '10 days' + h * interval '1 hour'
$$;

CREATE FUNCTION pg_temp.bid(n int) RETURNS uuid LANGUAGE sql AS $$
  SELECT ('40000000-0000-0000-0000-' || lpad(n::text, 12, '0'))::uuid
$$;

-- ---------- seed ----------
INSERT INTO organizations (id, name, short_name) VALUES
  ('30000000-0000-0000-0000-000000000001', 'Org One Full Name', 'Org1');

INSERT INTO users (id, employee_id, password_hash, first_name, last_name, organization_id, role, mobile_number) VALUES
  ('10000000-0000-0000-0000-000000000001', 'E001', 'x', 'Req',   'Uester', '30000000-0000-0000-0000-000000000001', 'user',     '0800000001'),
  ('10000000-0000-0000-0000-000000000002', 'E002', 'x', 'App',   'Rover1', '30000000-0000-0000-0000-000000000001', 'approver', '0800000002'),
  ('10000000-0000-0000-0000-000000000003', 'E003', 'x', 'Flt',   'Admin',  '30000000-0000-0000-0000-000000000001', 'admin',    '0800000003'),
  ('10000000-0000-0000-0000-000000000004', 'E004', 'x', 'Drv',   'One',    '30000000-0000-0000-0000-000000000001', 'driver',   '0800000004'),
  ('10000000-0000-0000-0000-000000000005', 'E005', 'x', 'Drv',   'Two',    '30000000-0000-0000-0000-000000000001', 'driver',   '0800000005');

INSERT INTO vehicles (id, plate, vehicle_type, seats, status, last_odometer) VALUES
  ('20000000-0000-0000-0000-000000000001', 'V1-4SEAT', 'sedan', 4, 'available',   0),
  ('20000000-0000-0000-0000-000000000002', 'V2-2SEAT', 'pickup', 2, 'available',   100),
  ('20000000-0000-0000-0000-000000000003', 'V3-OUT',   'van',   10, 'unavailable', 0);

-- helper ที่ใช้ seed ข้อมูล
CREATE FUNCTION pg_temp.mk(n int, s timestamptz, e timestamptz, pax int DEFAULT 1,
                           st booking_status DEFAULT 'pending_approval')
RETURNS void LANGUAGE sql AS $$
  INSERT INTO bookings (id, status, requester_id, requester_name, requester_org_id, requester_org_name,
                        requester_mobile, purpose, origin, destination, start_at, end_at, passengers)
  VALUES (pg_temp.bid(n), st, '10000000-0000-0000-0000-000000000001', 'Req Uester',
          '30000000-0000-0000-0000-000000000001', 'Org One Full Name', '0800000001',
          'test', 'A', 'B', s, e, array_fill('p'::text, ARRAY[pax]))
$$;

CREATE FUNCTION pg_temp.approve(n int) RETURNS void LANGUAGE sql AS $$
  UPDATE bookings SET status = 'approved', approver_id = '10000000-0000-0000-0000-000000000002',
         approver_name = 'App Rover1', approved_at = now() WHERE id = pg_temp.bid(n)
$$;

CREATE FUNCTION pg_temp.assign(n int, v int, d int) RETURNS void LANGUAGE sql AS $$
  UPDATE bookings SET status = 'assigned',
         vehicle_id = ('20000000-0000-0000-0000-' || lpad(v::text, 12, '0'))::uuid, vehicle_plate = 'V' || v,
         driver_id  = ('10000000-0000-0000-0000-' || lpad((d + 3)::text, 12, '0'))::uuid, driver_name = 'D' || d,
         fleet_admin_id = '10000000-0000-0000-0000-000000000003', fleet_admin_name = 'Flt Admin',
         assigned_at = now()
  WHERE id = pg_temp.bid(n)
$$;
-- d=1 -> E004 (Drv One), d=2 -> E005 (Drv Two)

-- =============================================================================
-- 1. เลขใบจอง
-- =============================================================================
SELECT pg_temp.mk(1, pg_temp.t(0), pg_temp.t(2), 2);
SELECT pg_temp.mk(2, pg_temp.t(40), pg_temp.t(42));
SELECT pg_temp.assert('booking_no = ปี-ลำดับ และนับต่อเนื่อง',
  (SELECT booking_no FROM bookings WHERE id = pg_temp.bid(1))
    = extract(year FROM now() AT TIME ZONE 'Asia/Bangkok')::int || '-1'
  AND (SELECT booking_no FROM bookings WHERE id = pg_temp.bid(2))
    = extract(year FROM now() AT TIME ZONE 'Asia/Bangkok')::int || '-2');

-- =============================================================================
-- 2. ข้อมูลไม่ถูกต้องตั้งแต่ยื่น
-- =============================================================================
SELECT pg_temp.expect_error('ใบใหม่ต้องเริ่มที่ pending_approval',
  $q$SELECT pg_temp.mk(90, pg_temp.t(5), pg_temp.t(6), 1, 'approved')$q$, '23514', 'must start as pending_approval');
SELECT pg_temp.expect_error('เวลาจบก่อนเวลาเริ่ม',
  $q$SELECT pg_temp.mk(91, pg_temp.t(5), pg_temp.t(4))$q$, '23514', 'end_at must be after');
SELECT pg_temp.expect_error('เวลาจบเท่ากับเวลาเริ่ม',
  $q$SELECT pg_temp.mk(92, pg_temp.t(5), pg_temp.t(5))$q$, '23514', 'end_at must be after');
SELECT pg_temp.expect_error('ผู้โดยสาร 0 คน',
  $q$SELECT pg_temp.mk(93, pg_temp.t(5), pg_temp.t(6), 0)$q$, '23514', 'ck_passengers');
SELECT pg_temp.expect_error('ผู้โดยสาร 51 คน',
  $q$SELECT pg_temp.mk(94, pg_temp.t(5), pg_temp.t(6), 51)$q$, '23514', 'ck_passengers');
SELECT pg_temp.expect_error('ชื่อผู้โดยสารว่าง',
  $q$UPDATE bookings SET passengers = ARRAY['a',''] WHERE id = pg_temp.bid(2)$q$, '23514', 'ck_passengers');
SELECT pg_temp.expect_error('เลือกเบิกค่าตอบแทนแต่ไม่ใส่รายละเอียด',
  $q$UPDATE bookings SET overtime_requested = true WHERE id = pg_temp.bid(2)$q$, '23514', 'ck_overtime');
SELECT pg_temp.ok('เลือกเบิกค่าตอบแทนพร้อมรายละเอียด',
  $q$UPDATE bookings SET overtime_requested = true, overtime_detail = '2 ชม.' WHERE id = pg_temp.bid(2)$q$);
SELECT pg_temp.expect_error('เบอร์โทรไม่ใช่ตัวเลข 10 หลัก',
  $q$INSERT INTO users (employee_id, password_hash, first_name, last_name, organization_id, role, mobile_number)
     VALUES ('E999','x','a','b','30000000-0000-0000-0000-000000000001','user','08abc')$q$, '23514', 'mobile_number_check');

-- =============================================================================
-- 3. การอนุมัติ
-- =============================================================================
SELECT pg_temp.expect_error('ห้ามหัวหน้าอนุมัติใบตัวเอง',
  $q$UPDATE bookings SET status = 'approved', approver_id = requester_id, approver_name = 'self', approved_at = now()
     WHERE id = pg_temp.bid(1)$q$, '23514', 'ck_no_self_approval');
SELECT pg_temp.expect_error('สถานะ approved ต้องมีผู้อนุมัติ',
  $q$UPDATE bookings SET status = 'approved' WHERE id = pg_temp.bid(1)$q$, '23514', 'ck_approver_present');
SELECT pg_temp.expect_error('ข้ามขั้น pending_approval -> assigned',
  $q$SELECT pg_temp.assign(1, 1, 1)$q$, '23514', 'illegal status transition');
SELECT pg_temp.expect_error('ข้ามขั้น pending_approval -> completed',
  $q$UPDATE bookings SET status = 'completed' WHERE id = pg_temp.bid(1)$q$, '23514', 'illegal status transition');

SELECT pg_temp.approve(1);
SELECT pg_temp.assign(1, 1, 1);   -- รถ V1, คนขับ 1, t(0)-t(2)
SELECT pg_temp.assert('happy path: approved -> assigned และ version เพิ่มทุกครั้งที่แก้ (1 -> 3)',
  (SELECT status = 'assigned' AND version = 3 FROM bookings WHERE id = pg_temp.bid(1)));

-- =============================================================================
-- 4. ซ้อนเวลา
-- =============================================================================
SELECT pg_temp.mk(3, pg_temp.t(1), pg_temp.t(3));
SELECT pg_temp.approve(3);
SELECT pg_temp.expect_error('รถคันเดียวกันซ้อนเวลา -> exclusion violation',
  $q$SELECT pg_temp.assign(3, 1, 2)$q$, '23P01', 'ex_vehicle_no_overlap');
SELECT pg_temp.expect_error('คนขับคนเดียวกันซ้อนเวลา (คนละรถ) -> exclusion violation',
  $q$SELECT pg_temp.assign(3, 2, 1)$q$, '23P01', 'ex_driver_no_overlap');

SELECT pg_temp.mk(4, pg_temp.t(2), pg_temp.t(4));   -- เริ่มตอนที่ใบ 1 จบพอดี
SELECT pg_temp.approve(4);
SELECT pg_temp.ok('ต่อกันพอดี (จบ 02:00 / เริ่ม 02:00) ไม่ถือว่าทับ',
  $q$SELECT pg_temp.assign(4, 1, 1)$q$);

-- =============================================================================
-- 5. ที่นั่ง / สถานะรถ
-- =============================================================================
SELECT pg_temp.mk(5, pg_temp.t(20), pg_temp.t(22), 5);
SELECT pg_temp.approve(5);
SELECT pg_temp.expect_error('ผู้โดยสาร 5 คน เกิน seat ของรถ 4 ที่นั่ง',
  $q$SELECT pg_temp.assign(5, 1, 2)$q$, '23514', 'exceeds vehicle seats');
SELECT pg_temp.expect_error('รถสถานะ unavailable จัดไม่ได้ (V3 มี 10 ที่นั่ง จึงไม่ใช่เรื่องที่นั่ง)',
  $q$SELECT pg_temp.assign(5, 3, 2)$q$, '23514', 'vehicle is not available');

-- =============================================================================
-- 6. ยกเลิก / ปล่อยรถ
-- =============================================================================
SELECT pg_temp.expect_error('ยกเลิกใบที่จัดรถแล้วโดยไม่ปล่อยรถ/คนขับ',
  $q$UPDATE bookings SET status = 'cancelled' WHERE id = pg_temp.bid(4)$q$, '23514', 'ck_resources_by_status');
SELECT pg_temp.ok('ยกเลิก + ปล่อยรถ/คนขับ ใน UPDATE เดียว',
  $q$UPDATE bookings SET status = 'cancelled', vehicle_id = NULL, driver_id = NULL,
            vehicle_plate = NULL, driver_name = NULL, assigned_at = NULL,
            fleet_admin_id = NULL, fleet_admin_name = NULL
     WHERE id = pg_temp.bid(4)$q$);
SELECT pg_temp.mk(6, pg_temp.t(2), pg_temp.t(4));
SELECT pg_temp.approve(6);
SELECT pg_temp.ok('ช่วงเวลาที่ปล่อยแล้วจัดให้ใบอื่นได้',
  $q$SELECT pg_temp.assign(6, 1, 1)$q$);

SELECT pg_temp.mk(7, pg_temp.t(60), pg_temp.t(62));
SELECT pg_temp.ok('ผู้จองยกเลิกตอน pending_approval (ก่อนเริ่ม)',
  $q$UPDATE bookings SET status = 'cancelled' WHERE id = pg_temp.bid(7)$q$);
SELECT pg_temp.expect_error('cancelled เป็นสถานะสุดท้าย',
  $q$UPDATE bookings SET status = 'pending_approval' WHERE id = pg_temp.bid(7)$q$, '23514', 'illegal status transition');

-- =============================================================================
-- 7. แก้ไขรายละเอียด
-- =============================================================================
SELECT pg_temp.expect_error('แก้รายละเอียดหลังจัดรถแล้วไม่ได้',
  $q$UPDATE bookings SET purpose = 'changed' WHERE id = pg_temp.bid(1)$q$, '23514', 'can only be edited');
SELECT pg_temp.ok('ผู้จัดรถเปลี่ยนรถ/คนขับตอน assigned ได้ (ไม่ใช่การแก้รายละเอียด)',
  $q$UPDATE bookings SET driver_id = '10000000-0000-0000-0000-000000000005', driver_name = 'D2'
     WHERE id = pg_temp.bid(1)$q$);

-- fleet_rejected -> แก้ -> ยื่นใหม่
SELECT pg_temp.mk(8, pg_temp.t(80), pg_temp.t(82));
SELECT pg_temp.approve(8);
UPDATE bookings SET status = 'fleet_rejected' WHERE id = pg_temp.bid(8);
SELECT pg_temp.ok('fleet_rejected: ผู้จองแก้ไขและยื่นใหม่ -> pending_approval',
  $q$UPDATE bookings SET status = 'pending_approval', purpose = 'edited' WHERE id = pg_temp.bid(8)$q$);
SELECT pg_temp.assert('แก้ไขถูกบันทึก', (SELECT purpose = 'edited' FROM bookings WHERE id = pg_temp.bid(8)));

-- หัวหน้าถอนอนุมัติ (ก่อนจัดรถ) และสถานะ rejected เป็นสุดท้าย
SELECT pg_temp.mk(9, pg_temp.t(90), pg_temp.t(92));
SELECT pg_temp.approve(9);
SELECT pg_temp.ok('หัวหน้าถอนอนุมัติก่อนจัดรถ approved -> rejected',
  $q$UPDATE bookings SET status = 'rejected' WHERE id = pg_temp.bid(9)$q$);
SELECT pg_temp.expect_error('rejected -> approved ยังไม่อนุญาต (รอตัดสินใจ 13.3 ข้อ 5)',
  $q$SELECT pg_temp.approve(9)$q$, '23514', 'illegal status transition');

-- =============================================================================
-- 8. ปิดงาน + เลขไมล์ (ใช้ใบที่เริ่มไปแล้ว: DB ไม่บังคับ "เริ่มไม่อยู่ในอดีต" นั่นเป็นหน้าที่ของ API)
-- =============================================================================
SELECT pg_temp.mk(10, now() - interval '3 hours', now() - interval '1 hour');
SELECT pg_temp.approve(10);
SELECT pg_temp.assign(10, 2, 2);   -- V2 (last_odometer = 100)

SELECT pg_temp.expect_error('ยกเลิกไม่ได้เมื่อเริ่มใช้งานไปแล้ว',
  $q$UPDATE bookings SET status = 'cancelled', vehicle_id = NULL, driver_id = NULL, assigned_at = NULL,
            fleet_admin_id = NULL WHERE id = pg_temp.bid(10)$q$, '23514', 'already started');
SELECT pg_temp.expect_error('ปิดงานโดยไม่มีเลขไมล์',
  $q$UPDATE bookings SET status = 'completed', completed_at = now() WHERE id = pg_temp.bid(10)$q$, '23514', 'ck_completed');
SELECT pg_temp.expect_error('เลขไมล์จบ <= เลขไมล์เริ่ม',
  $q$UPDATE bookings SET status = 'completed', completed_at = now(),
            km_start_expected = 100, km_start = 100, km_end = 100 WHERE id = pg_temp.bid(10)$q$, '23514', 'ck_completed');
SELECT pg_temp.expect_error('แก้เลขไมล์เริ่มจากค่าที่คาดไว้โดยไม่ใส่เหตุผล',
  $q$UPDATE bookings SET status = 'completed', completed_at = now(),
            km_start_expected = 100, km_start = 120, km_end = 150 WHERE id = pg_temp.bid(10)$q$, '23514', 'ck_km_start_reason');
SELECT pg_temp.ok('ปิดงาน: เลขไมล์เริ่มตรงกับค่าที่คาดไว้',
  $q$UPDATE bookings SET status = 'completed', completed_at = now(),
            km_start_expected = 100, km_start = 100, km_end = 150 WHERE id = pg_temp.bid(10)$q$);
SELECT pg_temp.assert('total_km คำนวณอัตโนมัติ = 50 และ vehicles.last_odometer ถูกอัปเดตเป็น 150',
  (SELECT total_km = 50 FROM bookings WHERE id = pg_temp.bid(10))
  AND (SELECT last_odometer = 150 FROM vehicles WHERE id = '20000000-0000-0000-0000-000000000002'));
SELECT pg_temp.expect_error('completed เป็นสถานะสุดท้าย',
  $q$UPDATE bookings SET status = 'cancelled', vehicle_id = NULL, driver_id = NULL, assigned_at = NULL,
            fleet_admin_id = NULL WHERE id = pg_temp.bid(10)$q$, '23514', 'illegal status transition');

SELECT pg_temp.mk(11, now() - interval '8 hours', now() - interval '5 hours');
SELECT pg_temp.approve(11);
SELECT pg_temp.assign(11, 2, 2);
SELECT pg_temp.ok('ปิดงาน: แก้เลขไมล์เริ่มพร้อมเหตุผล (150 -> 160)',
  $q$UPDATE bookings SET status = 'completed', completed_at = now(),
            km_start_expected = 150, km_start = 160, km_start_override_reason = 'ไมล์เดิมอ่านผิด',
            km_end = 200 WHERE id = pg_temp.bid(11)$q$);

-- =============================================================================
-- 9. ประวัติ (events) และตาราง transition
-- =============================================================================
SELECT pg_temp.expect_error('เหตุการณ์ปฏิเสธต้องมีหมายเหตุ',
  $q$INSERT INTO booking_events (booking_id, event_type, from_status, to_status, actor_name)
     VALUES (pg_temp.bid(9), 'rejected', 'approved', 'rejected', 'App Rover1')$q$, '23514', 'ck_reject_has_note');
SELECT pg_temp.ok('เหตุการณ์ปฏิเสธพร้อมหมายเหตุ',
  $q$INSERT INTO booking_events (booking_id, event_type, from_status, to_status, actor_name, note)
     VALUES (pg_temp.bid(9), 'rejected', 'approved', 'rejected', 'App Rover1', 'งบไม่พอ')$q$);
SELECT pg_temp.assert('ตาราง transition มี 11 เส้นทางตาม business-rules 13.2',
  (SELECT count(*) = 11 FROM booking_status_transitions));

DO $$ BEGIN RAISE NOTICE 'ALL TESTS PASSED'; END $$;
