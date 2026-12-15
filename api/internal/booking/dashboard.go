package booking

import (
	"context"
	"time"

	"carbooking/internal/auth"
)

// DashboardCounts are the raw numbers the store computes for one day and one instant.
type DashboardCounts struct {
	BookingsToday       int // assigned bookings whose period overlaps the day (including ones spanning it)
	VehiclesTotal       int
	VehiclesInUseNow    int // distinct vehicles held by an assigned booking that covers "now"
	VehiclesUnavailable int
}

// Dashboard is DashboardCounts for the Asia/Bangkok calendar day of Date.
type Dashboard struct {
	Date string // YYYY-MM-DD, Bangkok
	DashboardCounts
}

// Dashboard answers the admin's overview. Everything is computed from the
// bookings themselves; nothing is stored on the vehicle, so it cannot drift.
// The day is [00:00, 24:00) in Asia/Bangkok, whatever the server's own zone.
func (q *Queries) Dashboard(ctx context.Context, p auth.Principal) (Dashboard, error) {
	if p.Role != auth.RoleAdmin {
		return Dashboard{}, ErrForbidden
	}
	now := q.clock.Now()
	local := now.In(Bangkok)
	start := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, Bangkok)
	c, err := q.r.Dashboard(ctx, start, start.AddDate(0, 0, 1), now)
	if err != nil {
		return Dashboard{}, err
	}
	return Dashboard{Date: local.Format("2006-01-02"), DashboardCounts: c}, nil
}
