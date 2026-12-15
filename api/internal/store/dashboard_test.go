package store

import (
	"io"
	"log/slog"
	"testing"
	"time"

	"carbooking/internal/auth"
	"carbooking/internal/booking"
	"carbooking/internal/httpapi"
	"carbooking/internal/platform/clock"
)

func TestDashboardStore(t *testing.T) {
	f := setup(t)    // 3 vehicles, one of them unavailable
	same := slot(48) // one value for both, so their periods are identical by construction (see calendar_test)
	b1 := f.approved(t, same)
	b1, err := f.assign(b1, f.v4seat, f.driver)
	if err != nil {
		t.Fatal(err)
	}
	b2 := f.approved(t, same)
	b2, err = f.assign(b2, f.v9seat, f.driver2)
	if err != nil {
		t.Fatal(err)
	}
	_ = f.approved(t, slot(48)) // approved only: counts nowhere
	s, e := b1.StartAt, b1.EndAt
	later := f.approved(t, slot(200))
	if _, err := f.assign(later, f.v4seat, f.driver); err != nil {
		t.Fatal(err)
	}

	get := func(ds, de, now time.Time) booking.DashboardCounts {
		t.Helper()
		c, err := f.store.Dashboard(ctx, ds, de, now)
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	day := func(ds, de time.Time) int { return get(ds, de, s).BookingsToday }
	inUse := func(now time.Time) int { return get(s.Add(-time.Hour), e.Add(time.Hour), now).VehiclesInUseNow }
	h := time.Hour

	c := get(s.Add(-h), e.Add(h), s.Add(10*time.Minute))
	if c != (booking.DashboardCounts{BookingsToday: 2, VehiclesTotal: 3, VehiclesInUseNow: 2, VehiclesUnavailable: 1}) {
		t.Errorf("counts: %+v (the approved-only booking and the one 8 days away must not count)", c)
	}

	// the day is half-open [start, end): touching it at an end is not overlapping it
	for _, tc := range []struct {
		name   string
		ds, de time.Time
		want   int
	}{
		{"day ends exactly when they start", s.Add(-h), s, 0},
		{"day ends a second after they start", s.Add(-h), s.Add(time.Second), 2},
		{"day starts exactly when they end", e, e.Add(h), 0},
		{"day starts a second before they end", e.Add(-time.Second), e.Add(h), 2},
		{"they span the whole day", s.Add(10 * time.Minute), s.Add(20 * time.Minute), 2},
		{"day spans both of them", s.Add(-48 * h), e.Add(48 * h), 2},
		{"a day with nothing", s.Add(-72 * h), s.Add(-48 * h), 0},
	} {
		if got := day(tc.ds, tc.de); got != tc.want {
			t.Errorf("%s: %d, want %d", tc.name, got, tc.want)
		}
	}
	// "in use now": covers the instant, start inclusive, end exclusive
	for _, tc := range []struct {
		name string
		now  time.Time
		want int
	}{
		{"one second before", s.Add(-time.Second), 0},
		{"one microsecond before the start", s.Add(-time.Microsecond), 0},
		{"at the start", s, 2},
		{"inside", s.Add(30 * time.Minute), 2},
		{"one second before the end", e.Add(-time.Second), 2},
		{"one microsecond before the end", e.Add(-time.Microsecond), 2},
		{"at the end", e, 0},
		{"long after", e.Add(24 * h), 0},
	} {
		if got := inUse(tc.now); got != tc.want {
			t.Errorf("in use, %s: %d, want %d", tc.name, got, tc.want)
		}
	}

	// a completed trip no longer holds its vehicle, even if "now" is inside its planned period
	b1 = f.get(t, b1.ID)
	if _, err := f.svc.Complete(ctx, f.admin, b1.ID, booking.CompleteInput{Version: b1.Version, KMStart: 1000_00, KMEnd: 1010_00}); err != nil {
		t.Fatal(err)
	}
	if c := get(s.Add(-h), e.Add(h), s.Add(time.Minute)); c.VehiclesInUseNow != 1 || c.BookingsToday != 1 {
		t.Errorf("after completing b1 (b2 still assigned): %+v", c)
	}

	// a cancelled booking stops counting everywhere
	b2 = f.get(t, b2.ID) // current version (b1 was completed since b2 was assigned)
	if _, err := f.svc.Cancel(ctx, f.user, b2.ID, b2.Version, ""); err != nil {
		t.Fatal(err)
	}
	if c := get(s.Add(-h), e.Add(h), s.Add(time.Minute)); c.BookingsToday != 0 || c.VehiclesInUseNow != 0 {
		t.Errorf("after cancel: %+v", c)
	}
	// vehicles are counted from the vehicles table
	if _, err := f.pool.Exec(ctx, `UPDATE vehicles SET status = 'unavailable' WHERE id = $1::uuid`, f.v9seat); err != nil {
		t.Fatal(err)
	}
	if c := get(s.Add(-h), e.Add(h), s); c.VehiclesUnavailable != 2 || c.VehiclesTotal != 3 {
		t.Errorf("vehicles: %+v", c)
	}
}

func TestDashboardOverHTTP(t *testing.T) {
	f := setup(t)
	hash, _ := fastHasher.Hash("correct horse")
	if _, err := f.pool.Exec(ctx, `UPDATE users SET password_hash = $1, must_change_password = false`, hash); err != nil {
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
	admin := login("e4")
	r := admin.expect("dashboard", admin.call("GET", "/dashboard", ""), 200, "")
	today := time.Now().In(booking.Bangkok).Format("2006-01-02")
	if r.str("date") != today || r.body["vehicles_total"] != 3.0 || r.body["vehicles_unavailable"] != 1.0 ||
		r.body["vehicles_in_use_now"] != 0.0 || r.body["bookings_today"] != 0.0 {
		t.Errorf("%s (today is %s)", r.raw, today)
	}
	for _, emp := range []string{"e1", "e2", "e5"} {
		c := login(emp)
		c.expect("dashboard as "+emp, c.call("GET", "/dashboard", ""), 403, "FORBIDDEN")
	}
	anon := &client{t: t, h: h}
	anon.expect("no session", anon.call("GET", "/dashboard", ""), 401, "UNAUTHENTICATED")
}
