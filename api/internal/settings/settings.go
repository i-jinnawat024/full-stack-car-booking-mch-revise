// Package settings holds the few values an admin can change without a deploy.
// Today that is one: the minimum lead time for a booking.
package settings

import (
	"context"

	"carbooking/internal/auth"
	"carbooking/internal/platform/apperr"
)

const (
	MinLeadMaxDays = 365
)

// Booking is openapi BookingSettings.
type Booking struct {
	// MinLeadWorkingDays: how many working days (Mon–Fri, Bangkok) must lie
	// between today and the trip's start day. 0 = a trip may start later today.
	MinLeadWorkingDays int
}

// Store persists the settings. Booking returns an error if the stored value is
// missing or invalid (the schema seeds it); a silent default would hide a broken deployment.
type Store interface {
	Booking(ctx context.Context) (Booking, error)
	SetBooking(ctx context.Context, b Booking) (Booking, error)
}

type Service struct{ store Store }

func NewService(store Store) *Service { return &Service{store: store} }

// Booking may be read by any signed-in user: the booking form validates against it.
func (s *Service) Booking(ctx context.Context) (Booking, error) { return s.store.Booking(ctx) }

// UpdateBooking is admin-only and replaces the whole value. Bookings already
// made are not re-checked; the rule applies to new bookings and to edits of the date.
func (s *Service) UpdateBooking(ctx context.Context, p auth.Principal, b Booking) (Booking, error) {
	if p.Role != auth.RoleAdmin {
		return Booking{}, auth.ErrForbidden
	}
	if b.MinLeadWorkingDays < 0 || b.MinLeadWorkingDays > MinLeadMaxDays {
		return Booking{}, apperr.Invalid("min_lead.working_days", "must be between 0 and 365")
	}
	return s.store.SetBooking(ctx, b)
}
