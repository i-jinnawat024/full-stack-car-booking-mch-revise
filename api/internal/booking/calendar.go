package booking

import (
	"context"
	"time"

	"carbooking/internal/auth"
	"carbooking/internal/platform/apperr"
)

// MaxCalendarSpan bounds one calendar request (a month view plus its
// neighbouring weeks fits well inside it).
const MaxCalendarSpan = 100 * 24 * time.Hour

// CalendarEntry is a booked period as the store reads it: everything, unmasked.
// Only approved and assigned bookings appear (a booking rejected by fleet is not
// "booked"). Masking is the domain's job, not the store's.
type CalendarEntry struct {
	BookingID     string
	BookingNo     string
	Status        Status
	StartAt       time.Time
	EndAt         time.Time
	Purpose       string
	RequesterName string
	OrgName       string
}

type CalendarDetail struct {
	BookingNo     string
	Purpose       string
	RequesterName string
	OrgName       string
}

// CalendarEvent is what a caller may see of one booked period. Detail is nil
// exactly when Masked is true.
type CalendarEvent struct {
	BookingID string
	StartAt   time.Time
	EndAt     time.Time
	Status    Status
	Masked    bool
	Detail    *CalendarDetail
}

// SeesCalendarDetail: approvers and admins see who booked and why; everybody
// else sees only that the time is taken.
func SeesCalendarDetail(p auth.Principal) bool {
	return p.Role == auth.RoleApprover || p.Role == auth.RoleAdmin
}

// Calendar lists the booked periods that overlap [from, to) (a period that
// ends exactly at from, or starts exactly at to, is outside), earliest first.
// Any signed-in role may ask; what they get back depends on their role.
func (q *Queries) Calendar(ctx context.Context, p auth.Principal, from, to time.Time) ([]CalendarEvent, error) {
	var v apperr.Collector
	switch {
	case from.IsZero():
		v.Add("from", "required")
	case !to.After(from):
		v.Add("to", "must be after from")
	case to.Sub(from) > MaxCalendarSpan:
		v.Add("to", "the range may not be longer than 100 days")
	}
	if err := v.Err(); err != nil {
		return nil, err
	}
	rows, err := q.r.Calendar(ctx, from, to)
	if err != nil {
		return nil, err
	}
	detail := SeesCalendarDetail(p)
	out := make([]CalendarEvent, len(rows))
	for i, r := range rows {
		e := CalendarEvent{BookingID: r.BookingID, StartAt: r.StartAt, EndAt: r.EndAt, Status: r.Status, Masked: !detail}
		if detail {
			e.Detail = &CalendarDetail{BookingNo: r.BookingNo, Purpose: r.Purpose, RequesterName: r.RequesterName, OrgName: r.OrgName}
		}
		out[i] = e
	}
	return out, nil
}
