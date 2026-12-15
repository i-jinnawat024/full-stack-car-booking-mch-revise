package store

import (
	"context"
	"fmt"
	"strings"
	"time"

	"carbooking/internal/auth"
	"carbooking/internal/booking"
)

var _ booking.Reader = (*Store)(nil)

// Get reads a booking without locking it. Visibility is decided by the caller
// (booking.Queries applies CanView).
func (s *Store) Get(ctx context.Context, id string) (booking.Booking, error) {
	return selectBooking(ctx, s.pool, id, false)
}

func (s *Store) Events(ctx context.Context, id string) ([]booking.Event, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, at, event_type::text, coalesce(from_status::text, ''), to_status::text,
		       coalesce(actor_id::text, ''), actor_name, coalesce(note, '')
		FROM booking_events WHERE booking_id = $1::uuid ORDER BY at, id`, id)
	if err != nil {
		return nil, mapErr("events", err)
	}
	defer rows.Close()
	var out []booking.Event
	for rows.Next() {
		e := booking.Event{BookingID: id}
		var typ, from, to string
		var at time.Time
		if err := rows.Scan(&e.ID, &at, &typ, &from, &to, &e.ActorID, &e.ActorName, &e.Note); err != nil {
			return nil, mapErr("events", err)
		}
		e.At, e.Type, e.From, e.To = at, booking.EventType(typ), booking.Status(from), booking.Status(to)
		out = append(out, e)
	}
	return out, mapErr("events", rows.Err())
}

// queryBuilder collects positional arguments for dynamic SQL. Only the
// placeholders are interpolated into the SQL text; every value is a parameter.
type queryBuilder struct{ args []any }

func (q *queryBuilder) arg(v any) string {
	q.args = append(q.args, v)
	return fmt.Sprintf("$%d", len(q.args))
}

// visibility returns the WHERE fragment that mirrors booking.CanView. Keep the
// two in step: TestListVisibilityMatchesCanView compares them.
func visibility(q *queryBuilder, p auth.Principal) string {
	switch p.Role {
	case auth.RoleAdmin:
		return "TRUE"
	case auth.RoleApprover:
		org, me := q.arg(p.OrgID), q.arg(p.UserID)
		return fmt.Sprintf("(b.requester_org_id = %s::uuid OR u.role = 'approver' OR b.requester_id = %s::uuid)", org, me)
	case auth.RoleDriver:
		me := q.arg(p.UserID)
		return fmt.Sprintf("(b.driver_id = %s::uuid OR b.requester_id = %s::uuid)", me, me)
	}
	// role user, and (like CanView) anything unrecognised: only the caller's own bookings
	return fmt.Sprintf("b.requester_id = %s::uuid", q.arg(p.UserID))
}

var likeEscaper = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)

// orderBy: priority puts the work waiting on this role first. The expressions
// are constants (no user input is interpolated).
func orderBy(sort booking.Sort, role auth.Role) string {
	switch sort {
	case booking.SortNewest:
		return "b.created_at DESC, b.id DESC"
	case booking.SortStartAsc:
		return "b.start_at ASC, b.id ASC"
	}
	if role == auth.RoleAdmin {
		return `CASE b.status WHEN 'approved' THEN 0 WHEN 'assigned' THEN 1 WHEN 'pending_approval' THEN 2
		        WHEN 'completed' THEN 3 ELSE 4 END, b.created_at DESC, b.id DESC`
	}
	return `CASE b.status WHEN 'pending_approval' THEN 0 WHEN 'approved' THEN 1 WHEN 'assigned' THEN 2
	        WHEN 'completed' THEN 3 ELSE 4 END, b.created_at DESC, b.id DESC`
}

// List returns one page of what p may see. The query is expected to be
// normalised by booking.Queries (page >= 1, 1 <= page size <= 100, valid sort).
func (s *Store) List(ctx context.Context, p auth.Principal, in booking.ListQuery) (booking.ListResult, error) {
	var q queryBuilder
	where := []string{visibility(&q, p)}
	if in.Search != "" {
		like := q.arg("%" + likeEscaper.Replace(in.Search) + "%")
		where = append(where, fmt.Sprintf(`(b.booking_no ILIKE %[1]s OR b.purpose ILIKE %[1]s OR b.requester_name ILIKE %[1]s
		  OR b.vehicle_plate ILIKE %[1]s OR b.driver_name ILIKE %[1]s)`, like))
	}
	if in.OrgID != "" {
		where = append(where, "b.requester_org_id = "+q.arg(in.OrgID)+"::uuid")
	}
	if !in.StartFrom.IsZero() {
		where = append(where, "b.start_at >= "+q.arg(in.StartFrom))
	}
	if !in.StartTo.IsZero() {
		where = append(where, "b.start_at < "+q.arg(in.StartTo))
	}
	common := strings.Join(where, " AND ")
	const from = ` FROM bookings b JOIN users u ON u.id = b.requester_id WHERE `

	// counts per status ignore the status filter, so a status tab bar can show every tab's size
	countArgs := append([]any(nil), q.args...)
	rows, err := s.pool.Query(ctx, `SELECT b.status::text, count(*)`+from+common+` GROUP BY 1`, countArgs...)
	if err != nil {
		return booking.ListResult{}, mapErr("count bookings", err)
	}
	res := booking.ListResult{StatusCounts: map[booking.Status]int{}}
	selected := map[booking.Status]bool{}
	for _, st := range in.Statuses {
		selected[st] = true
	}
	for rows.Next() {
		var st string
		var n int
		if err := rows.Scan(&st, &n); err != nil {
			rows.Close()
			return booking.ListResult{}, mapErr("count bookings", err)
		}
		res.StatusCounts[booking.Status(st)] = n
		if len(selected) == 0 || selected[booking.Status(st)] {
			res.Total += n
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return booking.ListResult{}, mapErr("count bookings", err)
	}

	if len(in.Statuses) > 0 {
		names := make([]string, len(in.Statuses))
		for i, st := range in.Statuses {
			names[i] = string(st)
		}
		common += " AND b.status::text = ANY(" + q.arg(names) + ")"
	}
	limit, offset := q.arg(in.PageSize), q.arg((in.Page-1)*in.PageSize)
	rows, err = s.pool.Query(ctx,
		`SELECT `+bookingCols+`, u.role::text`+from+common+
			` ORDER BY `+orderBy(in.Sort, p.Role)+` LIMIT `+limit+` OFFSET `+offset, q.args...)
	if err != nil {
		return booking.ListResult{}, mapErr("list bookings", err)
	}
	defer rows.Close()
	for rows.Next() {
		var role string
		b, err := scanBooking(rows, &role)
		if err != nil {
			return booking.ListResult{}, mapErr("list bookings", err)
		}
		b.Requester.Role = auth.Role(role)
		res.Items = append(res.Items, b)
	}
	return res, mapErr("list bookings", rows.Err())
}
