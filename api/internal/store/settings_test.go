package store

import (
	"io"
	"log/slog"
	"testing"
	"time"

	"carbooking/internal/auth"
	"carbooking/internal/httpapi"
	"carbooking/internal/platform/clock"
	"carbooking/internal/settings"
)

func TestSettingsStore(t *testing.T) {
	f := setup(t)
	// the fixture starts from 0 (the initial migration seeds 1; the other tests need to book at short notice)
	b, err := f.store.Booking(ctx)
	if err != nil || b.MinLeadWorkingDays != 0 {
		t.Fatalf("starting value: %+v %v", b, err)
	}
	for _, n := range []int{0, 7, 365, 2} {
		got, err := f.store.SetBooking(ctx, settings.Booking{MinLeadWorkingDays: n})
		if err != nil || got.MinLeadWorkingDays != n {
			t.Errorf("set %d: %+v %v", n, got, err)
		}
		// the rule the booking service enforces reads the very same row
		if lead, err := f.store.MinLeadWorkingDays(ctx); err != nil || lead != n {
			t.Errorf("service sees %d, want %d (%v)", lead, n, err)
		}
	}
	if n := f.count(t, `SELECT count(*) FROM app_settings WHERE key = 'booking.min_lead'`); n != 1 {
		t.Errorf("%d rows: a write must update the one row, not add another", n)
	}
	// updated_at moves
	var before, after time.Time
	f.pool.QueryRow(ctx, `SELECT updated_at FROM app_settings WHERE key = 'booking.min_lead'`).Scan(&before)
	time.Sleep(20 * time.Millisecond)
	if _, err := f.store.SetBooking(ctx, settings.Booking{MinLeadWorkingDays: 4}); err != nil {
		t.Fatal(err)
	}
	f.pool.QueryRow(ctx, `SELECT updated_at FROM app_settings WHERE key = 'booking.min_lead'`).Scan(&after)
	if !after.After(before) {
		t.Errorf("updated_at did not move: %v -> %v", before, after)
	}
	// a row that is gone or broken is an error, never a silent default
	if _, err := f.pool.Exec(ctx, `UPDATE app_settings SET value = '{"working_days": -3}' WHERE key = 'booking.min_lead'`); err != nil {
		t.Fatal(err)
	}
	if _, err := f.store.Booking(ctx); err == nil {
		t.Error("an invalid stored value was accepted")
	}
	if _, err := f.pool.Exec(ctx, `DELETE FROM app_settings WHERE key = 'booking.min_lead'`); err != nil {
		t.Fatal(err)
	}
	if _, err := f.store.Booking(ctx); err == nil {
		t.Error("a missing setting was replaced by a default")
	}
	// and SetBooking restores it (upsert)
	if got, err := f.store.SetBooking(ctx, settings.Booking{MinLeadWorkingDays: 1}); err != nil || got.MinLeadWorkingDays != 1 {
		t.Errorf("upsert after delete: %+v %v", got, err)
	}
}

func TestSettingsOverHTTPChangeTheBookingRule(t *testing.T) {
	f := setup(t)
	hash, _ := fastHasher.Hash("correct horse")
	if _, err := f.pool.Exec(ctx, `UPDATE users SET password_hash = $1, must_change_password = false`, hash); err != nil {
		t.Fatal(err)
	}
	authSvc := auth.NewService(f.store, fastHasher, clock.System{}, auth.Options{SessionTTL: time.Hour})
	h := httpapi.NewHandler(httpapi.Deps{
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), DB: f.pool, Auth: authSvc,
		Commands: f.svc, Queries: f.queries(), Settings: settings.NewService(f.store),
	})
	login := func(emp string) *client {
		t.Helper()
		c := &client{t: t, h: h}
		r := c.call("POST", "/auth/login", `{"employee_id":"`+emp+`","password":"correct horse"}`)
		c.expect("login "+emp, r, 200, "")
		c.token, c.csrf = r.session, r.str("csrf_token")
		return c
	}
	admin, user := login("e4"), login("e1")

	if _, err := f.store.SetBooking(ctx, settings.Booking{MinLeadWorkingDays: 1}); err != nil {
		t.Fatal(err)
	}
	get := user.expect("everyone reads", user.call("GET", "/settings/booking", ""), 200, "")
	if get.obj("min_lead")["working_days"] != 1.0 {
		t.Errorf("start: %s", get.raw)
	}
	user.expect("user cannot write", user.call("PUT", "/settings/booking", `{"min_lead":{"working_days":0}}`), 403, "FORBIDDEN")
	admin.expect("out of range", admin.call("PUT", "/settings/booking", `{"min_lead":{"working_days":366}}`), 400, "VALIDATION_FAILED")
	admin.expect("negative", admin.call("PUT", "/settings/booking", `{"min_lead":{"working_days":-1}}`), 400, "VALIDATION_FAILED")
	if r := user.call("GET", "/settings/booking", ""); r.obj("min_lead")["working_days"] != 1.0 {
		t.Errorf("a refused write changed the value: %s", r.raw)
	}

	create := func() reply {
		d := slot(48) // two days away
		return user.call("POST", "/bookings", `{"purpose":"ประชุม","origin":"A","destination":"B","start_at":"`+d.StartAt.Format(time.RFC3339)+
			`","end_at":"`+d.EndAt.Format(time.RFC3339)+`","passengers":["ก"],"overtime_compensation":{"requested":false}}`)
	}
	// a very long lead time: the same booking is now too soon, and the form can read the new value
	r := admin.expect("raise", admin.call("PUT", "/settings/booking", `{"min_lead":{"working_days":200}}`), 200, "")
	if r.obj("min_lead")["working_days"] != 200.0 {
		t.Errorf("put: %s", r.raw)
	}
	if g := user.call("GET", "/settings/booking", ""); g.obj("min_lead")["working_days"] != 200.0 {
		t.Errorf("get after put: %s", g.raw)
	}
	user.expect("too soon under the new rule", create(), 422, "BOOKING_TOO_SOON")
	// no lead time at all: accepted
	admin.expect("lower", admin.call("PUT", "/settings/booking", `{"min_lead":{"working_days":0}}`), 200, "")
	user.expect("accepted under the new rule", create(), 201, "")
	// a start in the past is refused however small the lead
	past := time.Now().Add(-time.Hour).UTC().Format(time.RFC3339)
	user.expect("past", user.call("POST", "/bookings", `{"purpose":"x","origin":"A","destination":"B","start_at":"`+past+`","end_at":"`+
		time.Now().Add(time.Hour).UTC().Format(time.RFC3339)+`","passengers":["ก"],"overtime_compensation":{"requested":false}}`), 422, "START_IN_PAST")
}
