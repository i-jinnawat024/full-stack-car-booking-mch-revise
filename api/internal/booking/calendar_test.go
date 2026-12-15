package booking

import (
	"errors"
	"testing"
	"time"

	"carbooking/internal/auth"
)

func calEntries() []CalendarEntry {
	return []CalendarEntry{
		{BookingID: "b1", BookingNo: "2026-1", Status: StatusApproved, StartAt: testNow, EndAt: testNow.Add(time.Hour),
			Purpose: "ประชุมลับ", RequesterName: "สมชาย", OrgName: "ฝ่ายหนึ่ง"},
		{BookingID: "b2", BookingNo: "2026-2", Status: StatusAssigned, StartAt: testNow.Add(2 * time.Hour), EndAt: testNow.Add(3 * time.Hour),
			Purpose: "อบรม", RequesterName: "สมหญิง", OrgName: "ฝ่ายสอง"},
	}
}

func TestCalendarMasking(t *testing.T) {
	q, r := newQueries()
	r.cal = calEntries()
	from, to := testNow.Add(-time.Hour), testNow.Add(24*time.Hour)

	for _, p := range []auth.Principal{approver1, admin} {
		ev, err := q.Calendar(ctx, p, from, to)
		wantNoErr(t, string(p.Role), err)
		if len(ev) != 2 || ev[0].Masked || ev[0].Detail == nil ||
			*ev[0].Detail != (CalendarDetail{BookingNo: "2026-1", Purpose: "ประชุมลับ", RequesterName: "สมชาย", OrgName: "ฝ่ายหนึ่ง"}) ||
			ev[1].Status != StatusAssigned || ev[1].BookingID != "b2" {
			t.Errorf("%s: %+v", p.Role, ev)
		}
	}
	// users and drivers get the time and nothing about who or why, even their own bookings
	for _, p := range []auth.Principal{userA, userB, driver1, {Role: "unknown"}, {}} {
		ev, err := q.Calendar(ctx, p, from, to)
		wantNoErr(t, string(p.Role), err)
		if len(ev) != 2 {
			t.Fatalf("%s: %+v", p.Role, ev)
		}
		for i, e := range ev {
			if !e.Masked || e.Detail != nil {
				t.Errorf("%s event %d leaks detail: %+v", p.Role, i, e)
			}
			want := calEntries()[i]
			if e.BookingID != want.BookingID || !e.StartAt.Equal(want.StartAt) || !e.EndAt.Equal(want.EndAt) || e.Status != want.Status {
				t.Errorf("%s event %d: the time slot must still be shown: %+v", p.Role, i, e)
			}
		}
	}
	if !r.gotFrom.Equal(from) || !r.gotTo.Equal(to) {
		t.Errorf("range passed to the store: %v %v", r.gotFrom, r.gotTo)
	}
	// nothing booked: an empty, non-nil list
	r.cal = nil
	if ev, err := q.Calendar(ctx, userA, from, to); err != nil || ev == nil || len(ev) != 0 {
		t.Errorf("empty: %#v %v", ev, err)
	}
}

func TestCalendarRange(t *testing.T) {
	q, r := newQueries()
	r.cal = calEntries()
	from := testNow
	for _, tc := range []struct {
		name     string
		from, to time.Time
		field    string // "" = accepted
	}{
		{"ok", from, from.Add(time.Hour), ""},
		{"exactly 100 days", from, from.Add(MaxCalendarSpan), ""},
		{"100 days and a second", from, from.Add(MaxCalendarSpan + time.Second), "to"},
		{"to equals from", from, from, "to"},
		{"to before from", from, from.Add(-time.Hour), "to"},
		{"from missing", time.Time{}, from, "from"},
		{"to missing (zero time is before from)", from, time.Time{}, "to"},
	} {
		r.gotFrom, r.gotTo = time.Time{}, time.Time{}
		_, err := q.Calendar(ctx, userA, tc.from, tc.to)
		if tc.field == "" {
			wantNoErr(t, tc.name, err)
			continue
		}
		var ve *ValidationError
		if !errors.As(err, &ve) || len(ve.Fields) != 1 || ve.Fields[0].Field != tc.field {
			t.Errorf("%s: %v", tc.name, err)
		}
		if !r.gotFrom.IsZero() || !r.gotTo.IsZero() {
			t.Errorf("%s: an invalid range reached the store", tc.name)
		}
	}
}
