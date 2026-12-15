package booking

import (
	"context"
	"reflect"
	"strings"
	"testing"
	"time"

	"carbooking/internal/auth"
)

type fakeReader struct {
	bookings map[string]Booking
	events   map[string][]Event
	gotQuery ListQuery
	gotP     auth.Principal
	result   ListResult
	cands    Candidates
	cal      []CalendarEntry
	dash     DashboardCounts
	dashArgs []time.Time
	gotFrom  time.Time
	gotTo    time.Time
}

func (r *fakeReader) Get(_ context.Context, id string) (Booking, error) {
	b, ok := r.bookings[id]
	if !ok {
		return Booking{}, ErrNotFound
	}
	return b, nil
}
func (r *fakeReader) Events(_ context.Context, id string) ([]Event, error) { return r.events[id], nil }
func (r *fakeReader) List(_ context.Context, p auth.Principal, q ListQuery) (ListResult, error) {
	r.gotP, r.gotQuery = p, q
	return r.result, nil
}

func (r *fakeReader) Candidates(_ context.Context, id string) (Candidates, error) {
	if _, ok := r.bookings[id]; !ok {
		return Candidates{}, ErrNotFound
	}
	return r.cands, nil
}

func (r *fakeReader) Calendar(_ context.Context, from, to time.Time) ([]CalendarEntry, error) {
	r.gotFrom, r.gotTo = from, to
	return r.cal, nil
}

func (r *fakeReader) Dashboard(_ context.Context, ds, de, now time.Time) (DashboardCounts, error) {
	r.dashArgs = []time.Time{ds, de, now}
	return r.dash, nil
}

func newQueries() (*Queries, *fakeReader) {
	r := &fakeReader{bookings: map[string]Booking{}, events: map[string][]Event{}}
	return NewQueries(r, nil, &fixedClock{t: testNow}), r
}

func TestQueriesGet(t *testing.T) {
	q, r := newQueries()
	b := bookingFor(userA, StatusPendingApproval)
	r.bookings[b.ID] = b
	r.events[b.ID] = []Event{{ID: 1, Type: EventSubmitted}, {ID: 2, Type: EventEdited}}

	d, err := q.Get(ctx, userA, b.ID)
	wantNoErr(t, "owner", err)
	if !reflect.DeepEqual(d.AllowedActions, []Action{ActionEdit, ActionCancel}) || len(d.Events) != 2 {
		t.Errorf("detail: %+v", d)
	}

	d, err = q.Get(ctx, approver1, b.ID)
	wantNoErr(t, "approver", err)
	if !reflect.DeepEqual(d.AllowedActions, []Action{ActionApprove, ActionReject}) {
		t.Errorf("approver actions: %v", d.AllowedActions)
	}

	_, err = q.Get(ctx, userB, b.ID)
	wantErr(t, "someone who cannot see it", err, ErrNotFound)
	_, err = q.Get(ctx, userA, "missing")
	wantErr(t, "missing", err, ErrNotFound)

	// a driver may view a booking assigned to them but do nothing with it
	a := bookingFor(userA, StatusAssigned)
	a.ID = "b2"
	r.bookings[a.ID] = a
	d, err = q.Get(ctx, driver1, a.ID)
	wantNoErr(t, "assigned driver", err)
	if len(d.AllowedActions) != 0 {
		t.Errorf("driver actions: %v", d.AllowedActions)
	}
}

func TestQueriesListDefaultsAndActions(t *testing.T) {
	q, r := newQueries()
	pending := bookingFor(userA, StatusPendingApproval)
	assigned := bookingFor(userA, StatusAssigned)
	r.result = ListResult{
		Items:        []Booking{pending, assigned},
		Total:        2,
		StatusCounts: map[Status]int{StatusPendingApproval: 1, StatusAssigned: 1},
	}

	page, err := q.List(ctx, userA, ListQuery{Search: "  car  "})
	wantNoErr(t, "list", err)

	if r.gotQuery.Page != 1 || r.gotQuery.PageSize != DefaultPageSize || r.gotQuery.Sort != SortPriority || r.gotQuery.Search != "car" {
		t.Errorf("reader got %+v", r.gotQuery)
	}
	if r.gotP.UserID != userA.UserID {
		t.Error("the principal must reach the reader (it decides visibility)")
	}
	if page.Page != 1 || page.PageSize != DefaultPageSize || page.Total != 2 {
		t.Errorf("page: %+v", page)
	}
	if !reflect.DeepEqual(page.Items[0].AllowedActions, []Action{ActionEdit, ActionCancel}) ||
		!reflect.DeepEqual(page.Items[1].AllowedActions, []Action{ActionCancel}) {
		t.Errorf("actions: %v / %v", page.Items[0].AllowedActions, page.Items[1].AllowedActions)
	}
	if len(page.StatusCounts) != len(allStatuses) || page.StatusCounts[StatusRejected] != 0 || page.StatusCounts[StatusAssigned] != 1 {
		t.Errorf("counts must list every status: %v", page.StatusCounts)
	}
}

func TestQueriesListValidation(t *testing.T) {
	q, _ := newQueries()
	tests := []struct {
		name  string
		in    ListQuery
		field string
	}{
		{"negative page", ListQuery{Page: -1}, "page"},
		{"page size too big", ListQuery{PageSize: MaxPageSize + 1}, "page_size"},
		{"negative page size", ListQuery{PageSize: -5}, "page_size"},
		{"unknown sort", ListQuery{Sort: "random"}, "sort"},
		{"unknown status", ListQuery{Statuses: []Status{StatusApproved, "nope"}}, "status"},
		{"search too long", ListQuery{Search: strings.Repeat("ก", 101)}, "q"},
		{"inverted range", ListQuery{StartFrom: at(20, 0), StartTo: at(19, 0)}, "start_to"},
		{"empty range", ListQuery{StartFrom: at(20, 0), StartTo: at(20, 0)}, "start_to"},
	}
	for _, tc := range tests {
		_, err := q.List(ctx, userA, tc.in)
		if !fieldsOf(err)[tc.field] {
			t.Errorf("%s: expected error on %q, got %v", tc.name, tc.field, err)
		}
	}

	// the largest legal values are accepted and passed through untouched
	ok := ListQuery{
		Page: 3, PageSize: MaxPageSize, Sort: SortStartAsc, Statuses: []Status{StatusApproved},
		StartFrom: at(19, 0), StartTo: at(20, 0),
	}
	if _, err := q.List(ctx, userA, ok); err != nil {
		t.Errorf("valid query refused: %v", err)
	}
}

type vehicleStub map[string]Vehicle

func (v vehicleStub) Vehicle(_ context.Context, id string) (Vehicle, error) {
	x, ok := v[id]
	if !ok {
		return Vehicle{}, ErrNotFound
	}
	return x, nil
}

func TestPresentSuggestsKMStartOnlyWhileAssigned(t *testing.T) {
	r := &fakeReader{bookings: map[string]Booking{}, events: map[string][]Event{}}
	q := NewQueries(r, vehicleStub{"v1": {ID: "v1", LastOdometer: 123_45}}, &fixedClock{t: testNow})

	b := bookingFor(userA, StatusAssigned)
	b.Assignment = &Assignment{VehicleID: "v1"}
	d, err := q.Present(ctx, admin, b)
	wantNoErr(t, "assigned", err)
	if d.KMStartSuggested == nil || *d.KMStartSuggested != 123_45 {
		t.Errorf("suggestion = %v", d.KMStartSuggested)
	}

	for _, s := range []Status{StatusApproved, StatusCompleted, StatusCancelled} {
		b := bookingFor(userA, s)
		b.Assignment = &Assignment{VehicleID: "v1"} // completed bookings keep theirs
		d, err := q.Present(ctx, admin, b)
		wantNoErr(t, string(s), err)
		if d.KMStartSuggested != nil {
			t.Errorf("%s: suggestion %d must not be set", s, *d.KMStartSuggested)
		}
	}

	b.Assignment = &Assignment{VehicleID: "gone"}
	_, err = q.Present(ctx, admin, b)
	wantErr(t, "vehicle lookup failure surfaces", err, ErrNotFound)

	noLookup := NewQueries(r, nil, &fixedClock{t: testNow}) // a Queries without a vehicle source still works
	b.Assignment = &Assignment{VehicleID: "v1"}
	if d, err := noLookup.Present(ctx, admin, b); err != nil || d.KMStartSuggested != nil {
		t.Errorf("nil lookup: %+v %v", d, err)
	}
}

func TestLastNote(t *testing.T) {
	ev := func(t EventType, to Status, note string) Event { return Event{Type: t, To: to, Note: note} }
	history := []Event{
		ev(EventSubmitted, StatusPendingApproval, ""),
		ev(EventApproved, StatusApproved, "ok"),
		ev(EventFleetRejected, StatusFleetRejected, "no vehicle"),
		ev(EventResubmitted, StatusPendingApproval, ""),
		ev(EventRejected, StatusRejected, "not needed"),
	}
	for _, tc := range []struct {
		name   string
		status Status
		events []Event
		want   string
	}{
		{"rejected shows the latest rejection", StatusRejected, history, "not needed"},
		{"fleet-rejected shows the fleet note", StatusFleetRejected, history[:3], "no vehicle"},
		{"a later resubmit hides the old fleet note", StatusPendingApproval, history[:4], ""},
		{"approval notes are not rejection notes", StatusApproved, history[:2], ""},
		{"cancelled shows the cancel note", StatusCancelled, append(append([]Event(nil), history[:3]...), ev(EventCancelled, StatusCancelled, "plans changed")), "plans changed"},
		{"cancel without a note", StatusCancelled, []Event{ev(EventCancelled, StatusCancelled, "")}, ""},
		{"an older rejection is not picked for a different status", StatusCancelled, history[:3], ""},
		{"no events", StatusRejected, nil, ""},
		{"the newest of two fleet rejections wins", StatusFleetRejected, []Event{
			ev(EventFleetRejected, StatusFleetRejected, "first reason"),
			ev(EventResubmitted, StatusPendingApproval, ""),
			ev(EventApproved, StatusApproved, ""),
			ev(EventFleetRejected, StatusFleetRejected, "second reason"),
		}, "second reason"},
	} {
		if got := lastNote(tc.status, tc.events); got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.name, got, tc.want)
		}
	}
}
