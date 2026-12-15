package store

import (
	"errors"
	"io"
	"log/slog"
	"reflect"
	"testing"
	"time"

	"carbooking/internal/auth"
	"carbooking/internal/booking"
	"carbooking/internal/httpapi"
	"carbooking/internal/platform/clock"
)

func busyVehicles(c booking.Candidates) map[string]bool {
	m := map[string]bool{}
	for _, v := range c.Vehicles {
		m[v.Plate] = v.Busy
	}
	return m
}

func busyDrivers(c booking.Candidates) map[string]bool {
	m := map[string]bool{}
	for _, d := range c.Drivers {
		m[d.Name] = d.Busy
	}
	return m
}

func TestCandidates(t *testing.T) {
	f := setup(t) // v4seat 1กก, v9seat 2ขข, vBroken 3คค (unavailable); drivers คนขับหนึ่ง, คนขับสอง
	x := f.approved(t, slot(48))

	c, err := f.store.Candidates(ctx, x.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Vehicles) != 3 || len(c.Drivers) != 2 {
		t.Fatalf("%+v", c)
	}
	// ordered, fully populated, nobody busy yet
	first := c.Vehicles[0]
	if first.Plate != "1กก 1111" || first.Type != "รถตู้" || first.Seats != 4 || !first.Available || first.LastOdometer != 1000_00 || first.Busy {
		t.Errorf("first vehicle: %+v", first)
	}
	if c.Vehicles[2].Plate != "3คค 3333" || c.Vehicles[2].Available {
		t.Errorf("unavailable vehicle must be listed, flagged: %+v", c.Vehicles[2])
	}
	// ordered by name (Thai alphabet: สอง sorts before หนึ่ง)
	if c.Drivers[0].Name != "คนขับสอง ทดสอบ" || c.Drivers[1].Name != "คนขับหนึ่ง ทดสอบ" || c.Drivers[1].ID != f.driver.UserID || c.Drivers[0].ID != f.driver2.UserID {
		t.Errorf("drivers: %+v", c.Drivers)
	}
	for _, v := range c.Vehicles {
		if v.Busy {
			t.Errorf("%s busy with nothing assigned", v.Plate)
		}
	}

	// another booking at the very same time holds v4seat + driver
	y := f.approved(t, slot(48))
	y, err = f.assign(y, f.v4seat, f.driver)
	if err != nil {
		t.Fatal(err)
	}
	c, _ = f.store.Candidates(ctx, x.ID)
	if got, want := busyVehicles(c), map[string]bool{"1กก 1111": true, "2ขข 2222": false, "3คค 3333": false}; !reflect.DeepEqual(got, want) {
		t.Errorf("vehicles busy: %v", got)
	}
	if got, want := busyDrivers(c), map[string]bool{"คนขับหนึ่ง ทดสอบ": true, "คนขับสอง ทดสอบ": false}; !reflect.DeepEqual(got, want) {
		t.Errorf("drivers busy: %v", got)
	}

	// what the options call free, the database really accepts; what they call busy it refuses
	if _, err := f.assign(x, f.v4seat, f.driver2); !errors.Is(err, booking.ErrResourceConflict) {
		t.Errorf("busy vehicle accepted: %v", err)
	}
	if _, err := f.assign(x, f.v9seat, f.driver); !errors.Is(err, booking.ErrResourceConflict) {
		t.Errorf("busy driver accepted: %v", err)
	}

	// the booking itself never blocks itself: after assigning x to v9seat + driver2, x's own options show them free
	x2, err := f.assign(x, f.v9seat, f.driver2)
	if err != nil {
		t.Fatal(err)
	}
	c, _ = f.store.Candidates(ctx, x2.ID)
	if b := busyVehicles(c); b["2ขข 2222"] || !b["1กก 1111"] {
		t.Errorf("own assignment: %v", b)
	}
	if b := busyDrivers(c); b["คนขับสอง ทดสอบ"] || !b["คนขับหนึ่ง ทดสอบ"] {
		t.Errorf("own assignment (drivers): %v", b)
	}

	// a cancelled booking releases its vehicle and driver
	if _, err := f.svc.Cancel(ctx, f.user, y.ID, y.Version, ""); err != nil {
		t.Fatal(err)
	}
	c, _ = f.store.Candidates(ctx, x2.ID)
	if b := busyVehicles(c); b["1กก 1111"] {
		t.Errorf("cancelled booking still holds the vehicle: %v", b)
	}

	// back-to-back is not a conflict: z starts exactly when w ends
	w := f.approved(t, slot(100))
	if _, err := f.assign(w, f.v4seat, f.driver); err != nil {
		t.Fatal(err)
	}
	zd := slot(101)
	zd.StartAt, zd.EndAt = w.EndAt, w.EndAt.Add(time.Hour)
	z, err := f.svc.Create(ctx, f.user, booking.CreateInput{Details: zd})
	if err != nil {
		t.Fatal(err)
	}
	z, err = f.svc.Approve(ctx, f.approver, z.ID, z.Version, "")
	if err != nil {
		t.Fatal(err)
	}
	c, _ = f.store.Candidates(ctx, z.ID)
	if b := busyVehicles(c); b["1กก 1111"] {
		t.Errorf("back-to-back counted as a conflict: %v", b)
	}
	if _, err := f.assign(z, f.v4seat, f.driver); err != nil {
		t.Errorf("and the database agrees: %v", err)
	}
	// one minute of overlap is a conflict
	od := slot(100)
	od.StartAt, od.EndAt = w.EndAt.Add(-time.Minute), w.EndAt.Add(30*time.Minute)
	o, err := f.svc.Create(ctx, f.user, booking.CreateInput{Details: od})
	if err != nil {
		t.Fatal(err)
	}
	c, _ = f.store.Candidates(ctx, o.ID)
	if b := busyVehicles(c); !b["1กก 1111"] {
		t.Errorf("one minute of overlap missed: %v", b)
	}
	if b := busyDrivers(c); !b["คนขับหนึ่ง ทดสอบ"] || b["คนขับสอง ทดสอบ"] {
		t.Errorf("one minute of overlap missed for the driver: %v", b)
	}

	// only active drivers are offered
	if _, err := f.pool.Exec(ctx, `UPDATE users SET is_active = false WHERE employee_id = 'e6'`); err != nil {
		t.Fatal(err)
	}
	c, _ = f.store.Candidates(ctx, x.ID)
	if len(c.Drivers) != 1 || c.Drivers[0].ID != f.driver.UserID {
		t.Errorf("inactive driver offered: %+v", c.Drivers)
	}

	_, err = f.store.Candidates(ctx, noSuchID)
	wantErr(t, "missing booking", err, booking.ErrNotFound)
	_, err = f.store.Candidates(ctx, "junk")
	wantErr(t, "malformed id", err, booking.ErrNotFound)
}

func TestAssignmentOptionsOverHTTP(t *testing.T) {
	f := setup(t)
	hash, _ := fastHasher.Hash("correct horse")
	if _, err := f.pool.Exec(ctx, `UPDATE users SET password_hash = $1, must_change_password = false`, hash); err != nil {
		t.Fatal(err)
	}
	// a 1-seat vehicle makes "too few seats" real
	if _, err := f.pool.Exec(ctx, `INSERT INTO vehicles (plate, vehicle_type, seats, status, last_odometer) VALUES ('0ซซ 1', 'มอเตอร์ไซค์', 1, 'available', 5)`); err != nil {
		t.Fatal(err)
	}
	authSvc := auth.NewService(f.store, fastHasher, clock.System{}, auth.Options{SessionTTL: time.Hour})
	h := httpapi.NewHandler(httpapi.Deps{
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), DB: f.pool, Auth: authSvc,
		Commands: f.svc, Queries: f.queries(),
	})
	login := func(emp string) *client {
		t.Helper()
		c := &client{t: t, h: h}
		r := c.call("POST", "/auth/login", `{"employee_id":"`+emp+`","password":"correct horse"}`)
		c.expect("login "+emp, r, 200, "")
		c.token, c.csrf = r.session, r.str("csrf_token")
		return c
	}
	admin, user, approver := login("e4"), login("e1"), login("e2")

	b1 := f.approved(t, slot(48))
	b2 := f.approved(t, slot(48))
	pending, err := f.svc.Create(ctx, f.user, booking.CreateInput{Details: slot(60)})
	if err != nil {
		t.Fatal(err)
	}

	type opt struct {
		plate, name string
		selectable  bool
		reasons     []string
	}
	read := func(c *client, id string) (vs, ds []opt) {
		t.Helper()
		r := c.expect("options", c.call("GET", "/bookings/"+id+"/assignment-options", ""), 200, "")
		for _, x := range r.body["vehicles"].([]any) {
			m := x.(map[string]any)
			rs := []string{}
			for _, s := range m["reasons"].([]any) {
				rs = append(rs, s.(string))
			}
			vs = append(vs, opt{plate: m["vehicle"].(map[string]any)["plate"].(string), selectable: m["selectable"].(bool), reasons: rs})
		}
		for _, x := range r.body["drivers"].([]any) {
			m := x.(map[string]any)
			rs := []string{}
			for _, s := range m["reasons"].([]any) {
				rs = append(rs, s.(string))
			}
			ds = append(ds, opt{name: m["driver"].(map[string]any)["name"].(string), selectable: m["selectable"].(bool), reasons: rs})
		}
		return
	}
	byPlate := func(vs []opt) map[string]opt {
		m := map[string]opt{}
		for _, v := range vs {
			m[v.plate] = v
		}
		return m
	}

	vs, ds := read(admin, b1.ID)
	m := byPlate(vs)
	if len(vs) != 4 || len(ds) != 2 || vs[0].plate != "0ซซ 1" {
		t.Fatalf("vehicles %v drivers %v", vs, ds)
	}
	if !m["1กก 1111"].selectable || !m["2ขข 2222"].selectable ||
		m["3คค 3333"].selectable || !reflect.DeepEqual(m["3คค 3333"].reasons, []string{"UNAVAILABLE"}) ||
		m["0ซซ 1"].selectable || !reflect.DeepEqual(m["0ซซ 1"].reasons, []string{"SEATS_TOO_FEW"}) { // booking has 2 passengers
		t.Errorf("first look: %v", vs)
	}

	// admin picks what was offered, then the second booking sees them taken
	got := admin.call("POST", "/bookings/"+b1.ID+"/assign", `{"version":2,"vehicle_id":"`+f.v4seat+`","driver_id":"`+f.driver.UserID+`"}`)
	admin.expect("assign what was offered", got, 200, "")
	vs, ds = read(admin, b2.ID)
	m = byPlate(vs)
	if m["1กก 1111"].selectable || !reflect.DeepEqual(m["1กก 1111"].reasons, []string{"TIME_CONFLICT"}) || !m["2ขข 2222"].selectable {
		t.Errorf("after assign: %v", vs)
	}
	if ds[1].selectable || ds[1].name != "คนขับหนึ่ง ทดสอบ" || !reflect.DeepEqual(ds[1].reasons, []string{"TIME_CONFLICT"}) || !ds[0].selectable || ds[0].name != "คนขับสอง ทดสอบ" {
		t.Errorf("drivers after assign: %v", ds)
	}
	// and the assign endpoint says the same thing about a busy pair
	r := admin.call("POST", "/bookings/"+b2.ID+"/assign", `{"version":2,"vehicle_id":"`+f.v4seat+`","driver_id":"`+f.driver2.UserID+`"}`)
	admin.expect("busy vehicle", r, 409, "RESOURCE_CONFLICT")
	// a reassignment sees its own booking's holdings as free
	vs, _ = read(admin, b1.ID)
	if !byPlate(vs)["1กก 1111"].selectable {
		t.Errorf("own vehicle must stay selectable: %v", vs)
	}

	// access rules
	user.expect("owner", user.call("GET", "/bookings/"+b1.ID+"/assignment-options", ""), 403, "FORBIDDEN")
	approver.expect("approver", approver.call("GET", "/bookings/"+b1.ID+"/assignment-options", ""), 403, "FORBIDDEN")
	admin.expect("not yet approved", admin.call("GET", "/bookings/"+pending.ID+"/assignment-options", ""), 409, "ILLEGAL_TRANSITION")
	admin.expect("no such booking", admin.call("GET", "/bookings/"+noSuchID+"/assignment-options", ""), 404, "NOT_FOUND")
	admin.expect("malformed id", admin.call("GET", "/bookings/zzz/assignment-options", ""), 404, "NOT_FOUND")
	anon := &client{t: t, h: h}
	anon.expect("no session", anon.call("GET", "/bookings/"+b1.ID+"/assignment-options", ""), 401, "UNAUTHENTICATED")
}
