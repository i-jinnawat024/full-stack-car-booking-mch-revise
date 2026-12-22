package store

import (
	"context"
	"errors"
	"fmt"
	"os"
	"reflect"
	"regexp"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"carbooking/db"
	"carbooking/internal/auth"
	"carbooking/internal/booking"
	"carbooking/internal/migrate"
	"carbooking/internal/platform/clock"
)

// Integration tests: they need a real Postgres. Set TEST_DATABASE_URL to a
// server where the user may CREATE DATABASE (db/tests/store.sh starts a
// throwaway one in Docker). Without it the tests are skipped.

var ctx = context.Background()
var dbSeq atomic.Int64

// newPool creates an empty database, applies the migrations to it and returns a
// pool; the database is dropped when the test ends.
func newPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL not set (run db/tests/store.sh)")
	}
	admin, err := pgx.Connect(ctx, url)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	name := fmt.Sprintf("t_%d_%d", os.Getpid(), dbSeq.Add(1))
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+name); err != nil {
		t.Fatalf("create database: %v", err)
	}
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		t.Fatal(err)
	}
	cfg.ConnConfig.Database = name
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatalf("pool: %v", err)
	}
	t.Cleanup(func() {
		pool.Close()
		_, _ = admin.Exec(ctx, "DROP DATABASE "+name+" WITH (FORCE)")
		admin.Close(ctx)
	})
	ms, err := migrate.Load(db.Migrations, "migrations")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := migrate.Up(ctx, pool, ms); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	// the lead-time rule is covered by unit tests; here bookings may start any time in the future
	if _, err := pool.Exec(ctx, `UPDATE app_settings SET value = '{"working_days": 0}' WHERE key = 'booking.min_lead'`); err != nil {
		t.Fatal(err)
	}
	return pool
}

type fixture struct {
	pool                      *pgxpool.Pool
	store                     *Store
	svc                       *booking.Service
	org1, org2                string
	user, approver, approver2 auth.Principal
	admin, driver, driver2    auth.Principal
	userOrg2, approverOrg2    auth.Principal
	v4seat, v9seat, vBroken   string
}

func setup(t *testing.T) *fixture {
	t.Helper()
	pool := newPool(t)
	f := &fixture{pool: pool, store: New(pool)}
	f.svc = booking.NewService(f.store, f.store, clock.System{})

	one := func(sql string, args ...any) string {
		var id string
		if err := pool.QueryRow(ctx, sql, args...).Scan(&id); err != nil {
			t.Fatalf("seed: %v\n%s", err, sql)
		}
		return id
	}
	f.org1 = one(`INSERT INTO organizations (name, short_name) VALUES ('ฝ่ายหนึ่ง', 'ฝ1') RETURNING id::text`)
	f.org2 = one(`INSERT INTO organizations (name, short_name) VALUES ('ฝ่ายสอง', 'ฝ2') RETURNING id::text`)
	user := func(emp, first, org string, role auth.Role, active bool) auth.Principal {
		id := one(`INSERT INTO users (employee_id, password_hash, first_name, last_name, organization_id, role, mobile_number, is_active)
		           VALUES ($1, 'x', $2, 'ทดสอบ', $3::uuid, $4::user_role, '0812345678', $5) RETURNING id::text`,
			emp, first, org, string(role), active)
		return auth.Principal{UserID: id, Name: first + " ทดสอบ", OrgID: org, Role: role}
	}
	f.user = user("e1", "สมชาย", f.org1, auth.RoleUser, true)
	f.approver = user("e2", "หัวหน้าหนึ่ง", f.org1, auth.RoleApprover, true)
	f.approver2 = user("e3", "หัวหน้าสอง", f.org1, auth.RoleApprover, true)
	f.admin = user("e4", "ผู้จัดรถ", f.org2, auth.RoleAdmin, true)
	f.driver = user("e5", "คนขับหนึ่ง", f.org2, auth.RoleDriver, true)
	f.driver2 = user("e6", "คนขับสอง", f.org2, auth.RoleDriver, true)
	f.userOrg2 = user("e7", "สมหญิง", f.org2, auth.RoleUser, true)
	f.approverOrg2 = user("e8", "หัวหน้าสาม", f.org2, auth.RoleApprover, true)

	vehicle := func(plate string, seats int, status string, odo string) string {
		return one(`INSERT INTO vehicles (plate, vehicle_type, seats, status, last_odometer)
		            VALUES ($1, 'รถตู้', $2, $3::vehicle_status, $4::numeric) RETURNING id::text`, plate, seats, status, odo)
	}
	f.v4seat = vehicle("1กก 1111", 4, "available", "1000.00")
	f.v9seat = vehicle("2ขข 2222", 9, "available", "2000.00")
	f.vBroken = vehicle("3คค 3333", 4, "unavailable", "0")
	return f
}

// slot returns a one-hour trip starting `hours` from now, whole seconds only
// (Postgres keeps microseconds; this keeps round-trip comparisons exact).
func slot(hours int) booking.Details {
	start := time.Now().Add(time.Duration(hours) * time.Hour).Truncate(time.Second)
	return booking.Details{
		Purpose: "ประชุม", Origin: "สำนักงาน", Destination: "กรุงเทพ",
		StartAt: start, EndAt: start.Add(time.Hour),
		Passengers: []string{"สมชาย", "สมศรี"},
	}
}

func (f *fixture) approved(t *testing.T, d booking.Details) booking.Booking {
	t.Helper()
	b, err := f.svc.Create(ctx, f.user, booking.CreateInput{Details: d})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	b, err = f.svc.Approve(ctx, f.approver, b.ID, b.Version, "")
	if err != nil {
		t.Fatalf("approve: %v", err)
	}
	return b
}

func (f *fixture) assign(b booking.Booking, vehicle string, drv auth.Principal) (booking.Booking, error) {
	return f.svc.Assign(ctx, f.admin, b.ID, booking.AssignInput{Version: b.Version, VehicleID: vehicle, DriverID: drv.UserID})
}

func (f *fixture) get(t *testing.T, id string) booking.Booking {
	t.Helper()
	var b booking.Booking
	err := f.store.InTx(ctx, func(tx booking.Tx) (err error) { b, err = tx.Get(ctx, id); return })
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	return b
}

func (f *fixture) count(t *testing.T, sql string, args ...any) int {
	t.Helper()
	var n int
	if err := f.pool.QueryRow(ctx, sql, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func wantErr(t *testing.T, label string, got, want error) {
	t.Helper()
	if !errors.Is(got, want) {
		t.Errorf("%s: got %v, want %v", label, got, want)
	}
}

// ---------------------------------------------------------------- tests

func TestLifecycleAgainstRealDatabase(t *testing.T) {
	f := setup(t)
	d := slot(48)
	d.Overtime = booking.Overtime{Requested: true, Detail: "เบิกตามระเบียบ"}

	b, err := f.svc.Create(ctx, f.user, booking.CreateInput{Details: d, ContactMobile: "0899999999"})
	if err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(`^\d{4}-1$`).MatchString(b.No) || b.Version != 1 || b.Status != booking.StatusPendingApproval {
		t.Errorf("created: %+v", b)
	}
	if b.Requester.Name != "สมชาย ทดสอบ" || b.Requester.OrgName != "ฝ่ายหนึ่ง" || b.Requester.Mobile != "0899999999" ||
		b.Requester.Role != auth.RoleUser {
		t.Errorf("requester snapshot: %+v", b.Requester)
	}

	// everything the user typed survives a round trip
	got := f.get(t, b.ID)
	if !reflect.DeepEqual(got.Passengers, d.Passengers) || got.Overtime != d.Overtime ||
		!got.StartAt.Equal(d.StartAt) || !got.EndAt.Equal(d.EndAt) || got.Purpose != d.Purpose {
		t.Errorf("round trip: %+v", got)
	}

	b, err = f.svc.Approve(ctx, f.approver, b.ID, b.Version, "ok")
	if err != nil {
		t.Fatal(err)
	}
	b, err = f.assign(b, f.v4seat, f.driver)
	if err != nil {
		t.Fatal(err)
	}
	if b.Assignment == nil || b.Assignment.VehiclePlate != "1กก 1111" || b.Assignment.DriverName != "คนขับหนึ่ง ทดสอบ" ||
		b.Assignment.FleetAdminID != f.admin.UserID {
		t.Errorf("assignment: %+v", b.Assignment)
	}
	// the driver's phone comes with the command's result, and follows later profile changes
	if b.Assignment != nil && b.Assignment.DriverMobile != "0812345678" {
		t.Errorf("driver mobile after assign: %q", b.Assignment.DriverMobile)
	}
	if _, err := f.pool.Exec(ctx, `UPDATE users SET mobile_number = '0877777777' WHERE id = $1::uuid`, f.driver.UserID); err != nil {
		t.Fatal(err)
	}
	if a := f.get(t, b.ID).Assignment; a == nil || a.DriverMobile != "0877777777" {
		t.Errorf("driver mobile after a profile change: %+v", a)
	}

	b, err = f.svc.Complete(ctx, f.admin, b.ID, booking.CompleteInput{Version: b.Version, KMStart: 1000_00, KMEnd: 1100_50})
	if err != nil {
		t.Fatal(err)
	}
	if b.Completion.TotalKM() != 100_50 || b.Version != 4 {
		t.Errorf("completion: %+v version %d", b.Completion, b.Version)
	}

	// the DB trigger moved the vehicle's odometer forward
	v, err := f.store.Vehicle(ctx, f.v4seat)
	if err != nil || v.LastOdometer != 1100_50 {
		t.Errorf("vehicle after completion: %+v %v", v, err)
	}

	var types []string
	rows, _ := f.pool.Query(ctx, `SELECT event_type::text FROM booking_events WHERE booking_id = $1::uuid ORDER BY id`, b.ID)
	for rows.Next() {
		var s string
		_ = rows.Scan(&s)
		types = append(types, s)
	}
	if want := []string{"submitted", "approved", "assigned", "completed"}; !reflect.DeepEqual(types, want) {
		t.Errorf("events = %v", types)
	}
}

func TestOverlapIsRejectedAndRolledBack(t *testing.T) {
	f := setup(t)
	a := f.approved(t, slot(48))
	b := f.approved(t, slot(48)) // exactly the same period
	if _, err := f.assign(a, f.v4seat, f.driver); err != nil {
		t.Fatal(err)
	}
	events := f.count(t, `SELECT count(*) FROM booking_events`)

	_, err := f.assign(b, f.v4seat, f.driver2)
	wantErr(t, "same vehicle, same time", err, booking.ErrResourceConflict)
	_, err = f.assign(b, f.v9seat, f.driver)
	wantErr(t, "same driver, same time", err, booking.ErrResourceConflict)

	if got := f.get(t, b.ID); got.Status != booking.StatusApproved || got.Assignment != nil || got.Version != b.Version {
		t.Errorf("failed assign left changes: %+v", got)
	}
	if n := f.count(t, `SELECT count(*) FROM booking_events`); n != events {
		t.Errorf("failed assign wrote %d events", n-events)
	}

	// the explanation names who is in the way, for the vehicle and for the driver
	cs, err := f.store.Conflicts(ctx, b.ID, f.v4seat, f.driver2.UserID)
	if err != nil || len(cs) != 1 || cs[0].Resource != "vehicle" || cs[0].BookingID != a.ID || cs[0].BookingNo != a.No ||
		!cs[0].StartAt.Equal(a.StartAt) || !cs[0].EndAt.Equal(a.EndAt) {
		t.Errorf("vehicle conflict: %+v %v", cs, err)
	}
	cs, _ = f.store.Conflicts(ctx, b.ID, f.v9seat, f.driver.UserID)
	if len(cs) != 1 || cs[0].Resource != "driver" || cs[0].BookingID != a.ID {
		t.Errorf("driver conflict: %+v", cs)
	}
	cs, _ = f.store.Conflicts(ctx, b.ID, f.v4seat, f.driver.UserID)
	if len(cs) != 2 || cs[0].Resource != "driver" || cs[1].Resource != "vehicle" {
		t.Errorf("both conflicts: %+v", cs)
	}
	if cs, err := f.store.Conflicts(ctx, b.ID, f.v9seat, f.driver2.UserID); err != nil || len(cs) != 0 {
		t.Errorf("free resources reported busy: %+v %v", cs, err)
	}
	if cs, _ := f.store.Conflicts(ctx, a.ID, f.v4seat, f.driver.UserID); len(cs) != 0 {
		t.Errorf("a booking conflicts with itself: %+v", cs)
	}
	_, err = f.assign(b, f.v4seat, f.driver2) // through the service: the error now carries the details
	var rc *booking.ResourceConflictError
	if !errors.As(err, &rc) || len(rc.Conflicts) != 1 || rc.Conflicts[0].BookingID != a.ID {
		t.Errorf("service error lacks details: %#v", err)
	}

	// back-to-back is fine (periods are half-open), and so is a different slot
	next := slot(48)
	next.StartAt, next.EndAt = a.EndAt, a.EndAt.Add(time.Hour)
	c := f.approved(t, next)
	if _, err := f.assign(c, f.v4seat, f.driver); err != nil {
		t.Errorf("back-to-back assignment refused: %v", err)
	}

	// a neighbour that merely touches the period, and a completed booking, are not in the way
	if cs, err := f.store.Conflicts(ctx, c.ID, f.v4seat, f.driver.UserID); err != nil || len(cs) != 0 {
		t.Errorf("back-to-back booking reported as a conflict: %+v %v", cs, err)
	}
	x, y := f.approved(t, slot(96)), f.approved(t, slot(96))
	x, err = f.assign(x, f.v9seat, f.driver2)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Complete(ctx, f.admin, x.ID, booking.CompleteInput{Version: x.Version, KMStart: 2000_00, KMEnd: 2010_00}); err != nil {
		t.Fatal(err)
	}
	if cs, err := f.store.Conflicts(ctx, y.ID, f.v9seat, f.driver2.UserID); err != nil || len(cs) != 0 {
		t.Errorf("a completed booking holds nothing: %+v %v", cs, err)
	}
	if _, err := f.assign(y, f.v9seat, f.driver2); err != nil {
		t.Errorf("the DB accepts it, so must the explanation: %v", err)
	}

	// cancelling releases the vehicle and driver for someone else
	if _, err := f.svc.Cancel(ctx, f.user, a.ID, f.get(t, a.ID).Version, "dropped"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.assign(f.get(t, b.ID), f.v4seat, f.driver); err != nil {
		t.Errorf("vehicle not released by cancel: %v", err)
	}
}

func TestConcurrentCommandsOnOneBooking(t *testing.T) {
	f := setup(t)
	for i := 0; i < 5; i++ {
		b, err := f.svc.Create(ctx, f.user, booking.CreateInput{Details: slot(48 + i*3)})
		if err != nil {
			t.Fatal(err)
		}
		var wg sync.WaitGroup
		errs := make([]error, 2)
		wg.Add(2)
		go func() {
			defer wg.Done()
			_, errs[0] = f.svc.Approve(ctx, f.approver, b.ID, b.Version, "")
		}()
		go func() {
			defer wg.Done()
			_, errs[1] = f.svc.Reject(ctx, f.approver2, b.ID, b.Version, "no")
		}()
		wg.Wait()

		ok, conflicts := 0, 0
		for _, err := range errs {
			switch {
			case err == nil:
				ok++
			case errors.Is(err, booking.ErrVersionConflict):
				conflicts++
			default:
				t.Errorf("round %d: unexpected error %v", i, err)
			}
		}
		if ok != 1 || conflicts != 1 {
			t.Errorf("round %d: %d succeeded, %d conflicted (want 1 and 1): %v", i, ok, conflicts, errs)
		}
		if n := f.count(t, `SELECT count(*) FROM booking_events WHERE booking_id = $1::uuid AND event_type <> 'submitted'`, b.ID); n != 1 {
			t.Errorf("round %d: %d decision events, want 1", i, n)
		}
	}
}

func TestClearedFieldsBecomeNull(t *testing.T) {
	f := setup(t)
	b := f.approved(t, slot(48))
	b, err := f.svc.Reject(ctx, f.approver, b.ID, b.Version, "withdrawn")
	if err != nil {
		t.Fatal(err)
	}
	var nulls bool
	if err := f.pool.QueryRow(ctx, `SELECT approver_id IS NULL AND approver_name IS NULL AND approved_at IS NULL
	                                FROM bookings WHERE id = $1::uuid`, b.ID).Scan(&nulls); err != nil || !nulls {
		t.Errorf("approver columns not NULL after reject: %v %v", nulls, err)
	}
}

func TestNotFoundAndStaleVersion(t *testing.T) {
	f := setup(t)
	for _, id := range []string{"00000000-0000-0000-0000-000000000000", "not-a-uuid"} {
		_, err := f.svc.Approve(ctx, f.approver, id, 1, "")
		wantErr(t, "approve "+id, err, booking.ErrNotFound)
	}

	b, _ := f.svc.Create(ctx, f.user, booking.CreateInput{Details: slot(48)})
	// even without the service's own check, the UPDATE is version-guarded
	err := f.store.InTx(ctx, func(tx booking.Tx) error {
		cur, err := tx.Get(ctx, b.ID)
		if err != nil {
			return err
		}
		_, err = tx.Update(ctx, cur, cur.Version+7)
		return err
	})
	wantErr(t, "stale version at the store level", err, booking.ErrVersionConflict)
}

func TestTransactionRollback(t *testing.T) {
	f := setup(t)
	boom := errors.New("boom")
	err := f.store.InTx(ctx, func(tx booking.Tx) error {
		req, err := f.store.Requester(ctx, f.user.UserID)
		if err != nil {
			return err
		}
		if _, err := tx.Insert(ctx, booking.Booking{Requester: req, Details: slot(48)}); err != nil {
			return err
		}
		return boom
	})
	wantErr(t, "fn error is returned", err, boom)
	if n := f.count(t, `SELECT count(*) FROM bookings`); n != 0 {
		t.Errorf("%d bookings survived the rollback", n)
	}
	// the number counter rolled back too, so there is no gap
	b, _ := f.svc.Create(ctx, f.user, booking.CreateInput{Details: slot(48)})
	if !regexp.MustCompile(`-1$`).MatchString(b.No) {
		t.Errorf("booking number after rollback: %s", b.No)
	}
}

func TestDirectory(t *testing.T) {
	f := setup(t)

	r, err := f.store.Requester(ctx, f.approver.UserID)
	if err != nil || r.Name != "หัวหน้าหนึ่ง ทดสอบ" || r.OrgName != "ฝ่ายหนึ่ง" || r.Role != auth.RoleApprover || r.Mobile != "0812345678" {
		t.Errorf("requester: %+v %v", r, err)
	}
	_, err = f.store.Requester(ctx, "00000000-0000-0000-0000-000000000000")
	wantErr(t, "unknown requester", err, booking.ErrNotFound)

	v, err := f.store.Vehicle(ctx, f.v9seat)
	if err != nil || v.Seats != 9 || !v.Available || v.LastOdometer != 2000_00 || v.Plate != "2ขข 2222" {
		t.Errorf("vehicle: %+v %v", v, err)
	}
	if v, _ := f.store.Vehicle(ctx, f.vBroken); v.Available {
		t.Error("unavailable vehicle reported as available")
	}
	_, err = f.store.Vehicle(ctx, "nope")
	wantErr(t, "malformed vehicle id", err, booking.ErrNotFound)

	if d, err := f.store.Driver(ctx, f.driver.UserID); err != nil || d.Name != "คนขับหนึ่ง ทดสอบ" {
		t.Errorf("driver: %+v %v", d, err)
	}
	_, err = f.store.Driver(ctx, f.user.UserID) // a user who is not a driver
	wantErr(t, "non-driver as driver", err, booking.ErrNotFound)
	if _, err := f.pool.Exec(ctx, `UPDATE users SET is_active = false WHERE id = $1::uuid`, f.driver2.UserID); err != nil {
		t.Fatal(err)
	}
	_, err = f.store.Driver(ctx, f.driver2.UserID)
	wantErr(t, "inactive driver", err, booking.ErrNotFound)
	_, err = f.store.Requester(ctx, f.driver2.UserID)
	wantErr(t, "inactive requester", err, booking.ErrNotFound)

	if n, err := f.store.MinLeadWorkingDays(ctx); err != nil || n != 0 { // setup() sets 0
		t.Errorf("min lead: %d %v", n, err)
	}
	if _, err := f.pool.Exec(ctx, `UPDATE app_settings SET value = '{"working_days": 3}' WHERE key = 'booking.min_lead'`); err != nil {
		t.Fatal(err)
	}
	if n, _ := f.store.MinLeadWorkingDays(ctx); n != 3 {
		t.Errorf("min lead after change: %d", n)
	}
	if _, err := f.pool.Exec(ctx, `DELETE FROM app_settings WHERE key = 'booking.min_lead'`); err != nil {
		t.Fatal(err)
	}
	if _, err := f.store.MinLeadWorkingDays(ctx); err == nil {
		t.Error("a missing setting must be an error")
	}
	if err := f.store.Ping(ctx); err != nil {
		t.Errorf("ping: %v", err)
	}
}
