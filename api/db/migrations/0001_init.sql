-- =============================================================================
-- Car Booking: PostgreSQL schema (ฉบับร่าง)
-- อ้างอิง: docs/business-rules.md (ข้อ 13), docs/adr/0001
--
-- หลักการ
--   * invariant ของโดเมนบังคับที่ DB: กันรถ/คนขับซ้อนเวลา, state machine,
--     ห้ามอนุมัติตัวเอง, ที่นั่งรถ, ข้อมูลที่ต้องมีในแต่ละสถานะ
--   * สิ่งที่ DB ไม่ทำ (ทำที่ API): ใคร (role) ทำ transition ไหนได้, กฎจองล่วงหน้าขั้นต่ำ
--     (อ่านค่าจาก app_settings), กฎ "เริ่มไม่อยู่ในอดีต", การเขียน booking_events
--   * เวลาเก็บเป็น timestamptz เสมอ แสดงผลเป็น Asia/Bangkok ที่ UI
--   * ไฟล์นี้คือ migration แรก (schema ตั้งต้นทั้งก้อน) รันโดย cmd/migrate ใน transaction เดียว
--     ห้ามแก้หลังจาก apply ไปแล้ว: เพิ่มไฟล์ 0002_... แทน (docs/adr/0007)
-- =============================================================================

CREATE EXTENSION IF NOT EXISTS btree_gist;   -- จำเป็นสำหรับ EXCLUDE ... WITH = บน uuid

-- -----------------------------------------------------------------------------
-- Types
-- -----------------------------------------------------------------------------
CREATE TYPE user_role      AS ENUM ('user', 'approver', 'admin', 'driver');
CREATE TYPE vehicle_status AS ENUM ('available', 'unavailable');
CREATE TYPE booking_status AS ENUM (
  'pending_approval',  -- 1 รอหัวหน้าอนุมัติ
  'approved',          -- 2 หัวหน้าอนุมัติแล้ว รอผู้จัดรถ
  'fleet_rejected',    -- ผู้จัดรถไม่อนุมัติ (ผู้จองแก้แล้วยื่นใหม่ได้)
  'assigned',          -- 3 จัดรถสำเร็จ พร้อมใช้งาน
  'completed',         -- 4 เสร็จสิ้น (บันทึกเลขไมล์แล้ว)
  'rejected',          -- 5 หัวหน้าไม่อนุมัติ
  'cancelled'          -- 6 ผู้จองยกเลิก
);
CREATE TYPE booking_event_type AS ENUM (
  'submitted', 'edited', 'approved', 'rejected', 'fleet_rejected',
  'resubmitted', 'assigned', 'reassigned', 'cancelled', 'completed'
);

CREATE FUNCTION set_updated_at() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  NEW.updated_at := now();
  RETURN NEW;
END $$;

-- -----------------------------------------------------------------------------
-- organizations / users / sessions
-- -----------------------------------------------------------------------------
CREATE TABLE organizations (
  id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  name       text NOT NULL UNIQUE,          -- ชื่อเต็ม
  short_name text NOT NULL,                 -- ชื่อย่อสำหรับใบพิมพ์ (เดิม hard-code ใน print.js)
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE users (
  id                   uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  employee_id          text NOT NULL UNIQUE,   -- รหัสพนักงาน = username (เดิม numberID)
  password_hash        text NOT NULL,          -- argon2id (ทำที่ API)
  first_name           text NOT NULL,
  last_name            text NOT NULL,
  organization_id      uuid NOT NULL REFERENCES organizations(id),
  role                 user_role NOT NULL,
  mobile_number        text NOT NULL CHECK (mobile_number ~ '^[0-9]{10}$'),
  email                text,                   -- ไว้ใช้ reset รหัสผ่าน (เลิกใช้ปีเกิด)
  is_active            boolean NOT NULL DEFAULT true,  -- ปิดการใช้งานแทนการลบ (ใบจองอ้างถึง)
  must_change_password boolean NOT NULL DEFAULT true,
  created_at           timestamptz NOT NULL DEFAULT now(),
  updated_at           timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX users_org_role_idx ON users (organization_id, role);

CREATE TABLE sessions (
  id_hash    bytea PRIMARY KEY,               -- sha256 ของ token ใน cookie (ไม่เก็บ token ตรงๆ)
  user_id    uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  created_at timestamptz NOT NULL DEFAULT now(),
  expires_at timestamptz NOT NULL,
  CHECK (expires_at > created_at)
);
CREATE INDEX sessions_user_idx    ON sessions (user_id);
CREATE INDEX sessions_expires_idx ON sessions (expires_at);

-- -----------------------------------------------------------------------------
-- vehicles
-- -----------------------------------------------------------------------------
CREATE TABLE vehicles (
  id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  plate         text NOT NULL UNIQUE,                      -- ทะเบียน (เดิม register)
  vehicle_type  text NOT NULL,
  seats         smallint NOT NULL CHECK (seats > 0),
  status        vehicle_status NOT NULL DEFAULT 'available',
  last_odometer numeric(10,2) NOT NULL DEFAULT 0 CHECK (last_odometer >= 0),
  created_at    timestamptz NOT NULL DEFAULT now(),
  updated_at    timestamptz NOT NULL DEFAULT now()
);
-- สถานะ "กำลังใช้งาน" ไม่เก็บบนรถ (เดิม in_Progress/start_time/end_time เก็บซ้ำและเพี้ยน)
-- ให้คำนวณจาก bookings ที่ status = 'assigned' และ during ครอบคลุมเวลาปัจจุบัน

-- -----------------------------------------------------------------------------
-- เลขใบจอง: ปี(ค.ศ., เขตเวลา Asia/Bangkok)-ลำดับ เช่น 2026-17
-- ใช้ counter ต่อปีแบบ atomic; row lock ถือถึง commit จึงไม่มีช่องว่างแต่ insert พร้อมกันจะเรียงคิว
-- (ปริมาณงานระดับนี้ไม่เป็นปัญหา)
-- -----------------------------------------------------------------------------
CREATE TABLE booking_year_counters (
  year       integer PRIMARY KEY,
  last_value integer NOT NULL
);

CREATE FUNCTION next_booking_no() RETURNS text LANGUAGE plpgsql AS $$
DECLARE
  y integer := extract(year FROM (now() AT TIME ZONE 'Asia/Bangkok'))::integer;
  n integer;
BEGIN
  INSERT INTO booking_year_counters AS c (year, last_value) VALUES (y, 1)
  ON CONFLICT (year) DO UPDATE SET last_value = c.last_value + 1
  RETURNING last_value INTO n;
  RETURN y || '-' || n;
END $$;

-- -----------------------------------------------------------------------------
-- state machine: transition ที่อนุญาต (ใครทำได้ = ทำที่ API)
-- ยังไม่ใส่ rejected -> approved (ของเดิมทำได้ แต่ยังไม่ได้ตัดสินใจ ดู business-rules 13.3)
-- ถ้าตัดสินใจให้ทำได้: INSERT INTO booking_status_transitions VALUES ('rejected','approved');
-- -----------------------------------------------------------------------------
CREATE TABLE booking_status_transitions (
  from_status booking_status NOT NULL,
  to_status   booking_status NOT NULL,
  PRIMARY KEY (from_status, to_status)
);
INSERT INTO booking_status_transitions (from_status, to_status) VALUES
  ('pending_approval', 'approved'),
  ('pending_approval', 'rejected'),
  ('pending_approval', 'cancelled'),
  ('approved',         'rejected'),         -- หัวหน้าถอน: ก่อนจัดรถเท่านั้น
  ('approved',         'assigned'),
  ('approved',         'fleet_rejected'),
  ('approved',         'cancelled'),
  ('fleet_rejected',   'pending_approval'), -- ผู้จองแก้แล้วยื่นใหม่
  ('fleet_rejected',   'cancelled'),
  ('assigned',         'completed'),
  ('assigned',         'cancelled');

-- -----------------------------------------------------------------------------
-- bookings
-- -----------------------------------------------------------------------------
CREATE TABLE bookings (
  id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  booking_no text NOT NULL UNIQUE DEFAULT next_booking_no(),
  status     booking_status NOT NULL DEFAULT 'pending_approval',
  version    integer NOT NULL DEFAULT 1,   -- optimistic concurrency: UPDATE ... WHERE id=$1 AND version=$2
                                           -- (แทน edit-lock แบบ setTimeout ของเดิม)

  -- ผู้จอง: เก็บ FK + snapshot ณ ตอนยื่น (ไม่เขียนทับย้อนหลังเมื่อโปรไฟล์เปลี่ยน)
  requester_id       uuid NOT NULL REFERENCES users(id),
  requester_name     text NOT NULL,
  requester_org_id   uuid NOT NULL REFERENCES organizations(id),   -- ใช้กำหนดว่าหัวหน้าคนไหนเห็นใบนี้
  requester_org_name text NOT NULL,
  requester_mobile   text NOT NULL CHECK (requester_mobile ~ '^[0-9]{10}$'),

  -- รายละเอียดการเดินทาง
  purpose     text NOT NULL,
  origin      text NOT NULL,
  destination text NOT NULL,
  start_at    timestamptz NOT NULL,
  end_at      timestamptz NOT NULL,
  during      tstzrange GENERATED ALWAYS AS (tstzrange(start_at, end_at, '[)')) STORED,
              -- '[)' = ช่วงปิด-เปิด: งานที่จบ 10:00 กับงานที่เริ่ม 10:00 ไม่ถือว่าทับ (ไม่มี buffer)
  passengers      text[] NOT NULL,
  passenger_count smallint GENERATED ALWAYS AS (cardinality(passengers)) STORED,
  overtime_requested boolean NOT NULL DEFAULT false,   -- เบิกค่าตอบแทนล่วงเวลา (เดิมเป็นข้อความบังคับกรอกทุกใบ)
  overtime_detail    text,

  -- หัวหน้าอนุมัติ (snapshot ชื่อไว้สำหรับใบพิมพ์)
  approver_id   uuid REFERENCES users(id),
  approver_name text,
  approved_at   timestamptz,

  -- ผู้จัดรถจัดรถ + คนขับ (ทั้งคู่ต้องมีพร้อมกัน และมีเฉพาะสถานะ assigned/completed)
  vehicle_id        uuid REFERENCES vehicles(id),
  vehicle_plate     text,
  driver_id         uuid REFERENCES users(id),
  driver_name       text,
  fleet_admin_id    uuid REFERENCES users(id),
  fleet_admin_name  text,
  assigned_at       timestamptz,

  -- ปิดงาน
  km_start_expected        numeric(10,2),  -- = vehicles.last_odometer ตอนปิดงาน (API เป็นคนใส่)
  km_start                 numeric(10,2),
  km_start_override_reason text,           -- บังคับเมื่อ km_start <> km_start_expected
  km_end                   numeric(10,2),
  total_km                 numeric(10,2) GENERATED ALWAYS AS (km_end - km_start) STORED,
  completed_at             timestamptz,

  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),

  CONSTRAINT ck_period CHECK (end_at > start_at),
  CONSTRAINT ck_passengers CHECK (
    cardinality(passengers) BETWEEN 1 AND 50
    AND array_position(passengers, NULL) IS NULL
    AND array_position(passengers, '') IS NULL
  ),
  CONSTRAINT ck_overtime CHECK (
    NOT overtime_requested OR length(btrim(coalesce(overtime_detail, ''))) > 0
  ),
  -- หัวหน้าอนุมัติใบตัวเองไม่ได้
  CONSTRAINT ck_no_self_approval CHECK (approver_id IS NULL OR approver_id <> requester_id),
  CONSTRAINT ck_approver_present CHECK (
    status NOT IN ('approved', 'assigned', 'completed') OR approver_id IS NOT NULL
  ),
  -- รถ+คนขับต้องมีครบหรือไม่มีเลย และมีเฉพาะตอน assigned/completed
  -- (ยกเลิกใบที่จัดรถแล้ว = ต้องเคลียร์ vehicle_id/driver_id ใน UPDATE เดียวกัน เท่ากับปล่อยรถ)
  CONSTRAINT ck_resources_paired CHECK ((vehicle_id IS NULL) = (driver_id IS NULL)),
  CONSTRAINT ck_resources_by_status CHECK (
    (status IN ('assigned', 'completed'))
    = (vehicle_id IS NOT NULL AND driver_id IS NOT NULL AND assigned_at IS NOT NULL
       AND fleet_admin_id IS NOT NULL)
  ),
  CONSTRAINT ck_completed CHECK (
    status <> 'completed' OR (
      km_start IS NOT NULL AND km_end IS NOT NULL AND km_start_expected IS NOT NULL
      AND completed_at IS NOT NULL AND km_end > km_start
    )
  ),
  CONSTRAINT ck_km_start_reason CHECK (
    km_start IS NULL OR km_start_expected IS NULL OR km_start = km_start_expected
    OR length(btrim(coalesce(km_start_override_reason, ''))) > 0
  ),

  -- ห้ามจัดรถคันเดียวกัน / คนขับคนเดียวกัน ซ้อนช่วงเวลา (เฉพาะใบที่ assigned)
  -- ใบที่ completed แล้วไม่กินเวลาอีก (ปล่อยรถคืนตามการใช้งานจริง)
  CONSTRAINT ex_vehicle_no_overlap EXCLUDE USING gist (
    vehicle_id WITH =, during WITH &&
  ) WHERE (status = 'assigned'),
  CONSTRAINT ex_driver_no_overlap EXCLUDE USING gist (
    driver_id WITH =, during WITH &&
  ) WHERE (status = 'assigned')
);
CREATE INDEX bookings_requester_idx ON bookings (requester_id, created_at DESC);
CREATE INDEX bookings_org_status_idx ON bookings (requester_org_id, status, created_at DESC);
CREATE INDEX bookings_status_start_idx ON bookings (status, start_at);
CREATE INDEX bookings_driver_idx ON bookings (driver_id) WHERE driver_id IS NOT NULL;

-- Guard: กฎที่ CHECK แสดงไม่ได้ (ต้องดู OLD / อ่านตารางอื่น)
CREATE FUNCTION booking_guard() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
  v_seats  smallint;
  v_status vehicle_status;
BEGIN
  -- เช็กก่อนคอลัมน์ generated (during) ถูกคำนวณ เพื่อให้ error ชัดเจน
  IF NEW.end_at <= NEW.start_at THEN
    RAISE EXCEPTION 'end_at must be after start_at' USING ERRCODE = 'check_violation';
  END IF;

  IF TG_OP = 'INSERT' THEN
    IF NEW.status <> 'pending_approval' THEN
      RAISE EXCEPTION 'a new booking must start as pending_approval' USING ERRCODE = 'check_violation';
    END IF;
  ELSE
    NEW.version    := OLD.version + 1;
    NEW.updated_at := now();

    IF NEW.booking_no <> OLD.booking_no OR NEW.requester_id <> OLD.requester_id THEN
      RAISE EXCEPTION 'booking_no and requester_id are immutable' USING ERRCODE = 'check_violation';
    END IF;

    IF NEW.status IS DISTINCT FROM OLD.status THEN
      IF NOT EXISTS (
        SELECT 1 FROM booking_status_transitions t
        WHERE t.from_status = OLD.status AND t.to_status = NEW.status
      ) THEN
        RAISE EXCEPTION 'illegal status transition % -> %', OLD.status, NEW.status
          USING ERRCODE = 'check_violation';
      END IF;
      -- ยกเลิกได้ก่อนเริ่มใช้งาน (ก่อนเวลา start_at ของใบ) เท่านั้น
      IF NEW.status = 'cancelled' AND now() >= OLD.start_at THEN
        RAISE EXCEPTION 'cannot cancel a booking that has already started'
          USING ERRCODE = 'check_violation';
      END IF;
    END IF;

    -- แก้รายละเอียดได้เฉพาะตอน pending_approval / fleet_rejected
    IF OLD.status NOT IN ('pending_approval', 'fleet_rejected') AND
       ROW(NEW.purpose, NEW.origin, NEW.destination, NEW.start_at, NEW.end_at, NEW.passengers,
           NEW.overtime_requested, NEW.overtime_detail, NEW.requester_name,
           NEW.requester_org_id, NEW.requester_org_name, NEW.requester_mobile)
       IS DISTINCT FROM
       ROW(OLD.purpose, OLD.origin, OLD.destination, OLD.start_at, OLD.end_at, OLD.passengers,
           OLD.overtime_requested, OLD.overtime_detail, OLD.requester_name,
           OLD.requester_org_id, OLD.requester_org_name, OLD.requester_mobile)
    THEN
      RAISE EXCEPTION 'booking details can only be edited while pending_approval or fleet_rejected'
        USING ERRCODE = 'check_violation';
    END IF;
  END IF;

  -- ตอนกำหนดรถ: รถต้องพร้อมใช้งานและผู้โดยสารไม่เกินที่นั่ง
  -- (ที่นั่งไม่หักคนขับ — ผู้โดยสาร <= seats; ถ้าต้องหักคนขับ ให้เปลี่ยนเป็น seats - 1)
  IF NEW.vehicle_id IS NOT NULL
     AND (TG_OP = 'INSERT' OR NEW.vehicle_id IS DISTINCT FROM OLD.vehicle_id) THEN
    SELECT v.seats, v.status INTO v_seats, v_status FROM vehicles v WHERE v.id = NEW.vehicle_id;
    IF v_status <> 'available' THEN
      RAISE EXCEPTION 'vehicle is not available' USING ERRCODE = 'check_violation';
    END IF;
    IF cardinality(NEW.passengers) > v_seats THEN
      RAISE EXCEPTION 'passenger count (%) exceeds vehicle seats (%)',
        cardinality(NEW.passengers), v_seats USING ERRCODE = 'check_violation';
    END IF;
  END IF;

  RETURN NEW;
END $$;

CREATE TRIGGER bookings_guard
  BEFORE INSERT OR UPDATE ON bookings
  FOR EACH ROW EXECUTE FUNCTION booking_guard();

-- ปิดงานแล้วอัปเดตเลขไมล์ล่าสุดของรถ (เหมือนของเดิม: last_distance = kilometer_end)
CREATE FUNCTION booking_after_complete() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF NEW.status = 'completed' AND OLD.status <> 'completed' THEN
    UPDATE vehicles SET last_odometer = NEW.km_end WHERE id = NEW.vehicle_id;
  END IF;
  RETURN NULL;
END $$;

CREATE TRIGGER bookings_after_complete
  AFTER UPDATE OF status ON bookings
  FOR EACH ROW EXECUTE FUNCTION booking_after_complete();

CREATE TRIGGER organizations_updated_at BEFORE UPDATE ON organizations
  FOR EACH ROW EXECUTE FUNCTION set_updated_at();
CREATE TRIGGER users_updated_at BEFORE UPDATE ON users
  FOR EACH ROW EXECUTE FUNCTION set_updated_at();
CREATE TRIGGER vehicles_updated_at BEFORE UPDATE ON vehicles
  FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- -----------------------------------------------------------------------------
-- booking_events: ประวัติทุกการเปลี่ยนแปลง (audit) — API เขียนใน transaction เดียวกับการเปลี่ยนสถานะ
-- เก็บหมายเหตุการปฏิเสธ/ยกเลิก และรองรับ "ยื่นใหม่หลายรอบในใบเดียว"
-- -----------------------------------------------------------------------------
CREATE TABLE booking_events (
  id          bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  booking_id  uuid NOT NULL REFERENCES bookings(id) ON DELETE CASCADE,
  at          timestamptz NOT NULL DEFAULT now(),
  event_type  booking_event_type NOT NULL,
  from_status booking_status,
  to_status   booking_status NOT NULL,
  actor_id    uuid REFERENCES users(id),
  actor_name  text NOT NULL,                  -- snapshot
  note        text,
  CONSTRAINT ck_reject_has_note CHECK (
    event_type NOT IN ('rejected', 'fleet_rejected') OR length(btrim(coalesce(note, ''))) > 0
  )
);
CREATE INDEX booking_events_booking_idx ON booking_events (booking_id, at);

-- -----------------------------------------------------------------------------
-- app_settings: ค่าตั้งที่เปลี่ยนได้โดยไม่ deploy
-- booking.min_lead: จองล่วงหน้าขั้นต่ำ (ค่าเริ่มต้นที่เสนอ = 1 วันทำการ; API เป็นคนคำนวณวันทำการ)
-- -----------------------------------------------------------------------------
CREATE TABLE app_settings (
  key        text PRIMARY KEY,
  value      jsonb NOT NULL,
  updated_at timestamptz NOT NULL DEFAULT now()
);
INSERT INTO app_settings (key, value) VALUES ('booking.min_lead', '{"working_days": 1}');

-- ยังไม่อยู่ในไฟล์นี้: คลังเอกสาร / คู่มือ (จะเพิ่มเมื่อถึงเรื่องเก็บไฟล์บน S3)
