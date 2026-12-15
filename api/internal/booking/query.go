package booking

import (
	"context"
	"strings"
	"time"
	"unicode/utf8"

	"carbooking/internal/auth"
)

// Read side. Commands (service.go) and queries are separate: queries never take
// a lock or write an event, and they hand callers `allowed_actions` so the UI
// does not have to re-implement the policy.

type Sort string

const (
	SortPriority Sort = "priority"  // by urgency for the caller's role, then newest first
	SortNewest   Sort = "newest"    // created_at, newest first
	SortStartAsc Sort = "start_asc" // trip start, earliest first
)

const (
	DefaultPageSize = 20
	MaxPageSize     = 100
	maxSearchLen    = 100
)

var allStatuses = []Status{
	StatusPendingApproval, StatusApproved, StatusFleetRejected, StatusAssigned,
	StatusCompleted, StatusRejected, StatusCancelled,
}

type ListQuery struct {
	Search    string    // matches booking no, purpose, requester, vehicle plate, driver name
	Statuses  []Status  // empty = all
	OrgID     string    // requester's organisation; empty = all
	StartFrom time.Time // trip start >= (zero = no bound)
	StartTo   time.Time // trip start <  (zero = no bound)
	Sort      Sort
	Page      int // 1-based
	PageSize  int
}

// ListResult is what a Reader returns for one page. StatusCounts reflect every
// filter except Statuses; Total reflects all of them.
type ListResult struct {
	Items        []Booking
	Total        int
	StatusCounts map[Status]int
}

// Reader is implemented by the store. List must return exactly the bookings
// CanView allows for p (the store has a test that checks this against CanView).
type Reader interface {
	Get(ctx context.Context, id string) (Booking, error) // ErrNotFound if missing
	Events(ctx context.Context, id string) ([]Event, error)
	List(ctx context.Context, p auth.Principal, q ListQuery) (ListResult, error)
	// Candidates: the vehicles and drivers the booking could be assigned, with
	// time-conflict flags (see Candidates). ErrNotFound if the booking is missing.
	Candidates(ctx context.Context, bookingID string) (Candidates, error)
	// Calendar: approved and assigned bookings overlapping [from, to), ordered
	// by start_at then id. Never nil. The store does not mask anything.
	Calendar(ctx context.Context, from, to time.Time) ([]CalendarEntry, error)
	// Dashboard counts for the day [dayStart, dayEnd) and the instant now.
	Dashboard(ctx context.Context, dayStart, dayEnd, now time.Time) (DashboardCounts, error)
}

// View is a booking together with what the caller may do to it.
type View struct {
	Booking
	AllowedActions []Action
}

// Detail is a booking as the API shows it on its own: with its history and the
// two derived values the UI needs.
type Detail struct {
	View
	Events []Event // oldest first
	// KMStartSuggested is the assigned vehicle's last odometer: the default
	// km_start when closing the booking. Only set while assigned.
	KMStartSuggested *Odometer
	// LastNote is the note of the rejection or cancellation that put the booking
	// in its current status; empty in any other status.
	LastNote string
}

// VehicleLookup is the part of Directory the read side needs.
type VehicleLookup interface {
	Vehicle(ctx context.Context, id string) (Vehicle, error)
}

type Page struct {
	Items        []View
	Page         int
	PageSize     int
	Total        int
	StatusCounts map[Status]int // every status present, zero-filled
}

type Queries struct {
	r        Reader
	vehicles VehicleLookup // nil = no km_start suggestion
	clock    Clock
}

func NewQueries(r Reader, vehicles VehicleLookup, clock Clock) *Queries {
	return &Queries{r: r, vehicles: vehicles, clock: clock}
}

// Get returns a booking with its history. A booking the caller may not see is
// reported as ErrNotFound, exactly like one that does not exist.
func (q *Queries) Get(ctx context.Context, p auth.Principal, id string) (Detail, error) {
	b, err := q.r.Get(ctx, id)
	if err != nil {
		return Detail{}, err
	}
	if !CanView(p, b) {
		return Detail{}, ErrNotFound
	}
	return q.Present(ctx, p, b)
}

// Present builds the Detail for a booking the caller already holds, e.g. the
// result of a command. It does not check CanView: whoever just changed the
// booking could see it.
func (q *Queries) Present(ctx context.Context, p auth.Principal, b Booking) (Detail, error) {
	events, err := q.r.Events(ctx, b.ID)
	if err != nil {
		return Detail{}, err
	}
	d := Detail{
		View:     View{Booking: b, AllowedActions: AllowedActions(p, b, q.clock.Now())},
		Events:   events,
		LastNote: lastNote(b.Status, events),
	}
	if b.Status == StatusAssigned && b.Assignment != nil && q.vehicles != nil {
		v, err := q.vehicles.Vehicle(ctx, b.Assignment.VehicleID)
		if err != nil {
			return Detail{}, err
		}
		odo := v.LastOdometer
		d.KMStartSuggested = &odo
	}
	return d, nil
}

// lastNote returns the note of the newest rejection / cancellation event, but
// only if that event produced the booking's current status: after a resubmit
// the old rejection reason no longer describes where the booking is. (No status
// check of its own is needed: only rejection events can have a rejection
// status as their target.)
func lastNote(status Status, events []Event) string {
	for i := len(events) - 1; i >= 0; i-- {
		e := events[i]
		if e.To == status && (e.Type == EventRejected || e.Type == EventFleetRejected || e.Type == EventCancelled) {
			return e.Note
		}
	}
	return ""
}

// List returns one page of the bookings the caller may see.
func (q *Queries) List(ctx context.Context, p auth.Principal, in ListQuery) (Page, error) {
	in, err := normalize(in)
	if err != nil {
		return Page{}, err
	}
	res, err := q.r.List(ctx, p, in)
	if err != nil {
		return Page{}, err
	}
	now := q.clock.Now()
	items := make([]View, len(res.Items))
	for i, b := range res.Items {
		items[i] = View{Booking: b, AllowedActions: AllowedActions(p, b, now)}
	}
	counts := make(map[Status]int, len(allStatuses))
	for _, s := range allStatuses {
		counts[s] = res.StatusCounts[s]
	}
	return Page{Items: items, Page: in.Page, PageSize: in.PageSize, Total: res.Total, StatusCounts: counts}, nil
}

func normalize(in ListQuery) (ListQuery, error) {
	var errs []FieldError
	if in.Page == 0 {
		in.Page = 1
	}
	if in.Page < 1 {
		errs = append(errs, FieldError{Field: "page", Message: "must be 1 or more"})
	}
	if in.PageSize == 0 {
		in.PageSize = DefaultPageSize
	}
	if in.PageSize < 1 || in.PageSize > MaxPageSize {
		errs = append(errs, FieldError{Field: "page_size", Message: "must be between 1 and 100"})
	}
	switch in.Sort {
	case "":
		in.Sort = SortPriority
	case SortPriority, SortNewest, SortStartAsc:
	default:
		errs = append(errs, FieldError{Field: "sort", Message: "must be priority, newest or start_asc"})
	}
	for _, s := range in.Statuses {
		if !validStatus(s) {
			errs = append(errs, FieldError{Field: "status", Message: "unknown status " + string(s)})
		}
	}
	in.Search = strings.TrimSpace(in.Search)
	if utf8.RuneCountInString(in.Search) > maxSearchLen {
		errs = append(errs, FieldError{Field: "q", Message: "too long"})
	}
	if !in.StartFrom.IsZero() && !in.StartTo.IsZero() && !in.StartTo.After(in.StartFrom) {
		errs = append(errs, FieldError{Field: "start_to", Message: "must be after start_from"})
	}
	if len(errs) > 0 {
		return ListQuery{}, &ValidationError{Fields: errs}
	}
	return in, nil
}

func validStatus(s Status) bool {
	for _, v := range allStatuses {
		if v == s {
			return true
		}
	}
	return false
}
