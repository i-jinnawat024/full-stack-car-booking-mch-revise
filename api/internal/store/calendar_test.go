package store

import (
	"io"
	"log/slog"
	"sort"
	"strings"
	"testing"
	"time"

	"carbooking/internal/auth"
	"carbooking/internal/booking"
	"carbooking/internal/httpapi"
	"carbooking/internal/platform/clock"
)

func calIDs(es []booking.CalendarEntry) []string {
	out := []string{}
	for _, e := range es {
		out = append(out, e.BookingID)
	}
	return out
}

func equalIDs(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestCalendarStore(t *testing.T) {
	f := setup(t)
	pending, _ := f.svc.Create(ctx, f.user, booking.CreateInput{Details: slot(48)})
	fleetRej := f.approved(t, slot(48))
	fleetRej, err := f.svc.FleetReject(ctx, f.admin, fleetRej.ID, fleetRej.Version, "ไม่มีรถ")
	if err != nil {
		t.Fatal(err)
	}
	rejected, _ := f.svc.Create(ctx, f.user, booking.CreateInput{Details: slot(48)})
	if _, err := f.svc.Reject(ctx, f.approver, rejected.ID, rejected.Version, "ไม่อนุมัติ"); err != nil {
		t.Fatal(err)
	}
	cancelled := f.approved(t, slot(48))
	if _, err := f.svc.Cancel(ctx, f.user, cancelled.ID, cancelled.Version, ""); err != nil {
		t.Fatal(err)
	}
	approvedLate := f.approved(t, slot(72)) // starts later
	assignedEarly := f.approved(t, slot(48))
	assignedEarly, err = f.assign(assignedEarly, f.v4seat, f.driver)
	if err != nil {
		t.Fatal(err)
	}
	_ = pending

	from, to := time.Now().Add(24*time.Hour), time.Now().Add(120*time.Hour)
	got, err := f.store.Calendar(ctx, from, to)
	if err != nil {
		t.Fatal(err)
	}
	// only approved + assigned, earliest first
	if want := []string{assignedEarly.ID, approvedLate.ID}; !equalIDs(calIDs(got), want) {
		t.Fatalf("got %v, want %v (pending, fleet-rejected, rejected and cancelled must not appear)", calIDs(got), want)
	}
	e := got[0]
	if e.BookingNo != assignedEarly.No || e.Status != booking.StatusAssigned || e.Purpose != "ประชุม" ||
		e.RequesterName != "สมชาย ทดสอบ" || e.OrgName != "ฝ่ายหนึ่ง" || !e.StartAt.Equal(assignedEarly.StartAt) || !e.EndAt.Equal(assignedEarly.EndAt) {
		t.Errorf("entry: %+v", e)
	}
	if got[1].Status != booking.StatusApproved {
		t.Errorf("second: %+v", got[1])
	}

	// the range is half-open on both ends, like the overlap rule used for assignment
	s, en := assignedEarly.StartAt, assignedEarly.EndAt
	has := func(from, to time.Time) bool {
		t.Helper()
		es, err := f.store.Calendar(ctx, from, to)
		if err != nil {
			t.Fatal(err)
		}
		for _, x := range es {
			if x.BookingID == assignedEarly.ID {
				return true
			}
		}
		return false
	}
	for _, tc := range []struct {
		name     string
		from, to time.Time
		want     bool
	}{
		{"window ends exactly when it starts", s.Add(-time.Hour), s, false},
		{"window ends one second after it starts", s.Add(-time.Hour), s.Add(time.Second), true},
		{"window starts exactly when it ends", en, en.Add(time.Hour), false},
		{"window starts one second before it ends", en.Add(-time.Second), en.Add(time.Hour), true},
		{"window inside it", s.Add(10 * time.Minute), s.Add(20 * time.Minute), true},
		{"window around it", s.Add(-time.Hour), en.Add(time.Hour), true},
		{"window far away", s.Add(-48 * time.Hour), s.Add(-24 * time.Hour), false},
	} {
		if got := has(tc.from, tc.to); got != tc.want {
			t.Errorf("%s: got %v, want %v", tc.name, got, tc.want)
		}
	}
	if es, err := f.store.Calendar(ctx, from.Add(1000*time.Hour), to.Add(1000*time.Hour)); err != nil || es == nil || len(es) != 0 {
		t.Errorf("empty result must be a non-nil empty list: %#v %v", es, err)
	}

	// ties on start time are broken by id, so the order is stable (six of them,
	// so that insertion order matching id order by luck is a 1-in-720 chance)
	// one Details value for all six: slot() truncates "now" to the second, so calling
	// it six times can straddle a second boundary and the starts would then differ
	same := slot(96)
	first := f.approved(t, same)
	for i := 0; i < 5; i++ {
		f.approved(t, same)
	}
	es, _ := f.store.Calendar(ctx, first.StartAt.Add(-time.Minute), first.EndAt.Add(time.Minute))
	ids := calIDs(es)
	if len(ids) != 6 || !sort.StringsAreSorted(ids) {
		t.Errorf("same start: %v must be ordered by id", ids)
	}
}

func TestCalendarOverHTTP(t *testing.T) {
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
	b := f.approved(t, slot(48))
	b, err := f.assign(b, f.v4seat, f.driver)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = f.svc.Create(ctx, f.user, booking.CreateInput{Details: slot(50)}) // pending: invisible
	q := "/calendar/events?from=" + time.Now().UTC().Format(time.RFC3339) + "&to=" + time.Now().Add(10*24*time.Hour).UTC().Format(time.RFC3339)

	// approver, admin: detail
	for _, emp := range []string{"e2", "e8", "e4"} {
		c := login(emp)
		r := c.expect("calendar "+emp, c.call("GET", q, ""), 200, "")
		if !strings.HasPrefix(r.raw, `[{`) || strings.Count(r.raw, `"booking_id"`) != 1 ||
			!strings.Contains(r.raw, `"masked":false`) || !strings.Contains(r.raw, `"requester_name":"สมชาย ทดสอบ"`) ||
			!strings.Contains(r.raw, `"booking_no":"`+b.No+`"`) || !strings.Contains(r.raw, `"organization_name":"ฝ่ายหนึ่ง"`) {
			t.Errorf("%s: %s", emp, r.raw)
		}
	}
	// everybody else (incl. the booking's own requester and its driver): the slot only
	for _, emp := range []string{"e1", "e7", "e5", "e6"} {
		c := login(emp)
		r := c.expect("calendar "+emp, c.call("GET", q, ""), 200, "")
		for _, secret := range []string{"สมชาย", "ทดสอบ", "ประชุม", "ฝ่ายหนึ่ง", `"` + b.No + `"`, "detail", "requester", "purpose", "1กก", `"e1"`, "employee"} {
			if strings.Contains(r.raw, secret) {
				t.Errorf("%s sees %q: %s", emp, secret, r.raw)
			}
		}
		if !strings.Contains(r.raw, `"masked":true`) || !strings.Contains(r.raw, `"status":"assigned"`) || !strings.Contains(r.raw, `"start_at":"`) {
			t.Errorf("%s: %s", emp, r.raw)
		}
	}
	anon := &client{t: t, h: h}
	anon.expect("no session", anon.call("GET", q, ""), 401, "UNAUTHENTICATED")
	user := login("e1")
	user.expect("no range", user.call("GET", "/calendar/events", ""), 400, "VALIDATION_FAILED")
	user.expect("range too long", user.call("GET", "/calendar/events?from=2026-01-01T00:00:00Z&to=2027-06-01T00:00:00Z", ""), 400, "VALIDATION_FAILED")
	user.expect("backwards", user.call("GET", "/calendar/events?from=2026-02-01T00:00:00Z&to=2026-01-01T00:00:00Z", ""), 400, "VALIDATION_FAILED")
	if r := user.call("GET", "/calendar/events?from=2030-01-01T00:00:00Z&to=2030-01-31T00:00:00Z", ""); r.status != 200 || strings.TrimSpace(r.raw) != "[]" {
		t.Errorf("empty month: %d %q", r.status, r.raw)
	}
}
