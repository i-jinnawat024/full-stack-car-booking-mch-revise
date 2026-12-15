package booking

import (
	"testing"
	"time"

	"carbooking/internal/auth"
)

func TestDashboardAdminOnly(t *testing.T) {
	q, r := newQueries()
	r.dash = DashboardCounts{BookingsToday: 3, VehiclesTotal: 10, VehiclesInUseNow: 2, VehiclesUnavailable: 1}
	d, err := q.Dashboard(ctx, admin)
	wantNoErr(t, "admin", err)
	if d.DashboardCounts != r.dash {
		t.Errorf("counts: %+v", d)
	}
	r.dashArgs = nil
	for _, p := range []auth.Principal{userA, approver1, driver1, {Role: "x"}, {}} {
		_, err := q.Dashboard(ctx, p)
		wantErr(t, string(p.Role), err, ErrForbidden)
	}
	if r.dashArgs != nil {
		t.Error("a refused caller reached the store")
	}
}

// The day is the Asia/Bangkok day containing "now", whatever zone the clock is in.
func TestDashboardDayIsBangkokDay(t *testing.T) {
	for _, tc := range []struct {
		name  string
		now   time.Time
		date  string
		start time.Time // expected day start, as an instant
	}{
		{"midday", time.Date(2026, 12, 14, 12, 0, 0, 0, Bangkok), "2026-12-14", time.Date(2026, 12, 13, 17, 0, 0, 0, time.UTC)},
		{"just after Bangkok midnight, still the previous day in UTC", time.Date(2026, 12, 14, 0, 30, 0, 0, Bangkok), "2026-12-14", time.Date(2026, 12, 13, 17, 0, 0, 0, time.UTC)},
		{"the same instant given in UTC", time.Date(2026, 12, 13, 17, 30, 0, 0, time.UTC), "2026-12-14", time.Date(2026, 12, 13, 17, 0, 0, 0, time.UTC)},
		{"last minute of the Bangkok day", time.Date(2026, 12, 14, 23, 59, 0, 0, Bangkok), "2026-12-14", time.Date(2026, 12, 13, 17, 0, 0, 0, time.UTC)},
		{"exactly Bangkok midnight starts the next day", time.Date(2026, 12, 15, 0, 0, 0, 0, Bangkok), "2026-12-15", time.Date(2026, 12, 14, 17, 0, 0, 0, time.UTC)},
		{"New York clock reading", time.Date(2026, 12, 14, 12, 0, 0, 0, time.FixedZone("EST", -5*3600)), "2026-12-15", time.Date(2026, 12, 14, 17, 0, 0, 0, time.UTC)},
		{"year end", time.Date(2026, 12, 31, 23, 0, 0, 0, Bangkok), "2026-12-31", time.Date(2026, 12, 30, 17, 0, 0, 0, time.UTC)},
	} {
		r := &fakeReader{}
		q := NewQueries(r, nil, &fixedClock{t: tc.now})
		d, err := q.Dashboard(ctx, admin)
		wantNoErr(t, tc.name, err)
		if d.Date != tc.date {
			t.Errorf("%s: date %s, want %s", tc.name, d.Date, tc.date)
		}
		ds, de, now := r.dashArgs[0], r.dashArgs[1], r.dashArgs[2]
		if !ds.Equal(tc.start) || de.Sub(ds) != 24*time.Hour || !now.Equal(tc.now) {
			t.Errorf("%s: store got day [%v, %v) now %v", tc.name, ds, de, now)
		}
	}
}
