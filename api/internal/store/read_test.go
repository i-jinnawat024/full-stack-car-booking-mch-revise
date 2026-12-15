package store

import (
	"sort"
	"strings"
	"testing"
	"time"

	"carbooking/internal/auth"
	"carbooking/internal/booking"
	"carbooking/internal/platform/clock"
)

// dataset covers every status and several requesters.
type dataset struct {
	pending, otherOrg, byApprover, approved, assigned, cancelled, completed, rejected booking.Booking
	all                                                                               []booking.Booking
}

func (f *fixture) dataset(t *testing.T) dataset {
	t.Helper()
	k := 0
	mk := func(who auth.Principal, purpose string) booking.Booking {
		k++
		d := slot(48 + k*3)
		d.Purpose = purpose
		b, err := f.svc.Create(ctx, who, booking.CreateInput{Details: d})
		if err != nil {
			t.Fatalf("create %s: %v", purpose, err)
		}
		time.Sleep(5 * time.Millisecond) // distinct created_at for ordering assertions
		return b
	}
	approve := func(b booking.Booking, by auth.Principal) booking.Booking {
		b, err := f.svc.Approve(ctx, by, b.ID, b.Version, "")
		if err != nil {
			t.Fatalf("approve: %v", err)
		}
		return b
	}
	var ds dataset
	ds.pending = mk(f.user, "รอหัวหน้า")
	ds.otherOrg = mk(f.userOrg2, "ของฝ่ายสอง")
	ds.byApprover = mk(f.approver, "หัวหน้าจองเอง")
	ds.approved = approve(mk(f.user, "รออนุมัติรถ"), f.approver)

	var err error
	ds.assigned = approve(mk(f.user, "จัดรถแล้ว"), f.approver)
	if ds.assigned, err = f.assign(ds.assigned, f.v4seat, f.driver); err != nil {
		t.Fatal(err)
	}

	ds.cancelled = mk(f.user, "ยกเลิก")
	if ds.cancelled, err = f.svc.Cancel(ctx, f.user, ds.cancelled.ID, ds.cancelled.Version, ""); err != nil {
		t.Fatal(err)
	}

	ds.completed = approve(mk(f.user, "เสร็จแล้ว"), f.approver)
	if ds.completed, err = f.assign(ds.completed, f.v9seat, f.driver2); err != nil {
		t.Fatal(err)
	}
	if ds.completed, err = f.svc.Complete(ctx, f.admin, ds.completed.ID,
		booking.CompleteInput{Version: ds.completed.Version, KMStart: 2000_00, KMEnd: 2010_00}); err != nil {
		t.Fatal(err)
	}

	ds.rejected = mk(f.user, "ถูกปฏิเสธ")
	if ds.rejected, err = f.svc.Reject(ctx, f.approver, ds.rejected.ID, ds.rejected.Version, "no"); err != nil {
		t.Fatal(err)
	}
	ds.all = []booking.Booking{ds.pending, ds.otherOrg, ds.byApprover, ds.approved, ds.assigned, ds.cancelled, ds.completed, ds.rejected}
	return ds
}

func (f *fixture) queries() *booking.Queries {
	return booking.NewQueries(f.store, f.store, clock.System{})
}

func ids(items []booking.View) []string {
	out := make([]string, len(items))
	for i, v := range items {
		out[i] = v.ID
	}
	return out
}

func sorted(in []string) []string {
	out := append([]string(nil), in...)
	sort.Strings(out)
	return out
}

func equalSets(a, b []string) bool {
	a, b = sorted(a), sorted(b)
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

// The SQL visibility filter and the Go policy are two implementations of one
// rule. This test is what keeps them identical.
func TestListVisibilityMatchesCanView(t *testing.T) {
	f := setup(t)
	ds := f.dataset(t)
	q := f.queries()

	people := map[string]auth.Principal{
		"user": f.user, "user of org2": f.userOrg2, "approver org1": f.approver, "approver org2": f.approverOrg2,
		"admin": f.admin, "driver": f.driver, "driver2": f.driver2, "driver without bookings": {UserID: f.driver.UserID, OrgID: f.org2, Role: auth.RoleDriver},
		"unrecognised role":           {UserID: f.user.UserID, OrgID: f.org1, Role: "hacker"},
		"unrecognised role, stranger": {UserID: f.driver2.UserID, OrgID: f.org1, Role: "hacker"},
	}
	// loaded the same way the command side loads them (role of requester included)
	loaded := make([]booking.Booking, len(ds.all))
	for i, b := range ds.all {
		loaded[i] = f.get(t, b.ID)
	}
	for name, p := range people {
		var want []string
		for _, b := range loaded {
			if booking.CanView(p, b) {
				want = append(want, b.ID)
			}
		}
		page, err := q.List(ctx, p, booking.ListQuery{PageSize: 100})
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if !equalSets(ids(page.Items), want) || page.Total != len(want) {
			t.Errorf("%s: SQL shows %d bookings, CanView allows %d\n  sql:  %v\n  want: %v", name, len(page.Items), len(want), ids(page.Items), want)
		}
		// and Get agrees too
		for _, b := range loaded {
			_, err := q.Get(ctx, p, b.ID)
			if (err == nil) != booking.CanView(p, b) {
				t.Errorf("%s: Get(%s) err=%v, CanView=%v", name, b.Purpose, err, booking.CanView(p, b))
			}
		}
	}
}

func TestListFiltersAndCounts(t *testing.T) {
	f := setup(t)
	ds := f.dataset(t)
	q := f.queries()
	list := func(p auth.Principal, in booking.ListQuery) booking.Page {
		t.Helper()
		in.PageSize = 100
		page, err := q.List(ctx, p, in)
		if err != nil {
			t.Fatal(err)
		}
		return page
	}
	purposes := func(page booking.Page) []string {
		var out []string
		for _, v := range page.Items {
			out = append(out, v.Purpose)
		}
		return out
	}

	t.Run("status filter narrows items and total but not the counts", func(t *testing.T) {
		page := list(f.admin, booking.ListQuery{Statuses: []booking.Status{booking.StatusApproved, booking.StatusAssigned}})
		if !equalSets(ids(page.Items), []string{ds.approved.ID, ds.assigned.ID}) || page.Total != 2 {
			t.Errorf("items %v total %d", purposes(page), page.Total)
		}
		c := page.StatusCounts
		if c[booking.StatusPendingApproval] != 3 || c[booking.StatusApproved] != 1 || c[booking.StatusAssigned] != 1 ||
			c[booking.StatusCompleted] != 1 || c[booking.StatusCancelled] != 1 || c[booking.StatusRejected] != 1 || c[booking.StatusFleetRejected] != 0 {
			t.Errorf("counts: %v", c)
		}
	})

	t.Run("counts respect visibility", func(t *testing.T) {
		page := list(f.userOrg2, booking.ListQuery{})
		if page.Total != 1 || page.StatusCounts[booking.StatusPendingApproval] != 1 || page.StatusCounts[booking.StatusApproved] != 0 {
			t.Errorf("org2 user: total %d counts %v", page.Total, page.StatusCounts)
		}
	})

	t.Run("search", func(t *testing.T) {
		for _, tc := range []struct {
			name, term string
			want       []string
		}{
			{"purpose, case-insensitive latin and thai", "จัดรถ", []string{"จัดรถแล้ว"}},
			{"requester name", "สมหญิง", []string{"ของฝ่ายสอง"}},
			{"vehicle plate", "1กก", []string{"จัดรถแล้ว"}},
			{"driver name", "คนขับสอง", []string{"เสร็จแล้ว"}},
			{"booking number", ds.rejected.No + "", nil}, // exact number, resolved below
			{"percent sign is literal", "100%", nil},
			{"underscore is literal", "_", nil},
			{"backslash is literal", `\`, nil},
			{"no match", "zzzz", nil},
		} {
			page := list(f.admin, booking.ListQuery{Search: tc.term})
			got := purposes(page)
			if tc.name == "booking number" {
				if len(got) != 1 || got[0] != "ถูกปฏิเสธ" {
					t.Errorf("%s %q: %v", tc.name, tc.term, got)
				}
				continue
			}
			if !equalSets(got, tc.want) {
				t.Errorf("%s %q: got %v, want %v", tc.name, tc.term, got, tc.want)
			}
		}
	})

	t.Run("organisation of the requester", func(t *testing.T) {
		page := list(f.admin, booking.ListQuery{OrgID: f.org2})
		if len(page.Items) != 1 || page.Items[0].ID != ds.otherOrg.ID {
			t.Errorf("got %v", purposes(page))
		}
	})

	t.Run("trip start range [from, to)", func(t *testing.T) {
		from, to := ds.approved.StartAt, ds.assigned.StartAt // approved comes before assigned in the dataset
		page := list(f.admin, booking.ListQuery{StartFrom: from, StartTo: to})
		if !equalSets(ids(page.Items), []string{ds.approved.ID}) {
			t.Errorf("half-open range: %v (from is inclusive, to is exclusive)", purposes(page))
		}
	})
}

func TestListSorting(t *testing.T) {
	f := setup(t)
	f.dataset(t)
	q := f.queries()

	rank := func(role auth.Role, s booking.Status) int {
		order := []booking.Status{booking.StatusPendingApproval, booking.StatusApproved, booking.StatusAssigned, booking.StatusCompleted}
		if role == auth.RoleAdmin {
			order = []booking.Status{booking.StatusApproved, booking.StatusAssigned, booking.StatusPendingApproval, booking.StatusCompleted}
		}
		for i, o := range order {
			if o == s {
				return i
			}
		}
		return len(order)
	}
	for name, p := range map[string]auth.Principal{"admin": f.admin, "approver": f.approver} {
		page, err := q.List(ctx, p, booking.ListQuery{PageSize: 100})
		if err != nil {
			t.Fatal(err)
		}
		for i := 1; i < len(page.Items); i++ {
			a, b := page.Items[i-1], page.Items[i]
			ra, rb := rank(p.Role, a.Status), rank(p.Role, b.Status)
			if ra > rb || (ra == rb && a.CreatedAt.Before(b.CreatedAt)) {
				t.Errorf("%s: %q (%s) before %q (%s)", name, a.Purpose, a.Status, b.Purpose, b.Status)
			}
		}
		if page.Items[0].Status != map[string]booking.Status{"admin": booking.StatusApproved, "approver": booking.StatusPendingApproval}[name] {
			t.Errorf("%s: first item is %s", name, page.Items[0].Status)
		}
	}

	newest, _ := q.List(ctx, f.admin, booking.ListQuery{Sort: booking.SortNewest, PageSize: 100})
	for i := 1; i < len(newest.Items); i++ {
		if newest.Items[i-1].CreatedAt.Before(newest.Items[i].CreatedAt) {
			t.Error("newest: not in descending created_at order")
		}
	}
	start, _ := q.List(ctx, f.admin, booking.ListQuery{Sort: booking.SortStartAsc, PageSize: 100})
	for i := 1; i < len(start.Items); i++ {
		if start.Items[i-1].StartAt.After(start.Items[i].StartAt) {
			t.Error("start_asc: not in ascending start order")
		}
	}
}

func TestListPagination(t *testing.T) {
	f := setup(t)
	ds := f.dataset(t)
	q := f.queries()

	var seen []string
	for page := 1; page <= 4; page++ {
		got, err := q.List(ctx, f.admin, booking.ListQuery{Page: page, PageSize: 3, Sort: booking.SortNewest})
		if err != nil {
			t.Fatal(err)
		}
		if got.Total != len(ds.all) || got.Page != page || got.PageSize != 3 {
			t.Errorf("page %d: %+v", page, got)
		}
		wantLen := map[int]int{1: 3, 2: 3, 3: 2, 4: 0}[page]
		if len(got.Items) != wantLen {
			t.Errorf("page %d has %d items, want %d", page, len(got.Items), wantLen)
		}
		seen = append(seen, ids(got.Items)...)
	}
	all := map[string]bool{}
	for _, id := range seen {
		if all[id] {
			t.Errorf("booking %s appears on two pages", id)
		}
		all[id] = true
	}
	if len(all) != len(ds.all) {
		t.Errorf("pages cover %d of %d bookings", len(all), len(ds.all))
	}
}

func TestListAllowedActionsAndDetail(t *testing.T) {
	f := setup(t)
	ds := f.dataset(t)
	q := f.queries()

	page, err := q.List(ctx, f.approver, booking.ListQuery{PageSize: 100})
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range page.Items {
		switch v.ID {
		case ds.pending.ID:
			if strings.Join(actions(v), ",") != "approve,reject" {
				t.Errorf("pending: %v", v.AllowedActions)
			}
		case ds.byApprover.ID: // the approver's own booking: cannot approve it
			if strings.Join(actions(v), ",") != "edit,cancel" {
				t.Errorf("own booking: %v", v.AllowedActions)
			}
		case ds.assigned.ID:
			if len(v.AllowedActions) != 0 {
				t.Errorf("assigned: %v", v.AllowedActions)
			}
		}
	}

	d, err := q.Get(ctx, f.user, ds.completed.ID)
	if err != nil {
		t.Fatal(err)
	}
	if d.Status != booking.StatusCompleted || d.Completion == nil || d.Completion.TotalKM() != 10_00 ||
		d.Assignment == nil || d.CreatedAt.IsZero() || d.UpdatedAt.Before(d.CreatedAt) {
		t.Errorf("detail: %+v", d.Booking)
	}
	var types []booking.EventType
	for i, e := range d.Events {
		types = append(types, e.Type)
		if i > 0 && e.ID <= d.Events[i-1].ID {
			t.Error("events not in order")
		}
	}
	want := []booking.EventType{booking.EventSubmitted, booking.EventApproved, booking.EventAssigned, booking.EventCompleted}
	if len(types) != len(want) {
		t.Fatalf("events: %v", types)
	}
	for i := range want {
		if types[i] != want[i] {
			t.Errorf("events: %v, want %v", types, want)
		}
	}
	if d.Events[1].ActorName != f.approver.Name || d.Events[1].From != booking.StatusPendingApproval || d.Events[1].To != booking.StatusApproved {
		t.Errorf("approve event: %+v", d.Events[1])
	}

	if _, err := q.Get(ctx, f.user, "not-a-uuid"); err == nil {
		t.Error("malformed id must be not-found")
	}
}

func actions(v booking.View) []string {
	out := make([]string, len(v.AllowedActions))
	for i, a := range v.AllowedActions {
		out[i] = string(a)
	}
	return out
}
