package store

import (
	"context"
	"fmt"

	"carbooking/internal/settings"
)

var _ settings.Store = (*Store)(nil)

// Booking reads booking.min_lead through the same query the booking service uses
// for its rule, so what the form shows is what the server enforces.
func (s *Store) Booking(ctx context.Context) (settings.Booking, error) {
	n, err := s.MinLeadWorkingDays(ctx)
	if err != nil {
		return settings.Booking{}, err
	}
	return settings.Booking{MinLeadWorkingDays: n}, nil
}

func (s *Store) SetBooking(ctx context.Context, b settings.Booking) (settings.Booking, error) {
	_, err := s.pool.Exec(ctx, `
		INSERT INTO app_settings (key, value) VALUES ('booking.min_lead', jsonb_build_object('working_days', $1::int))
		ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value, updated_at = now()`, b.MinLeadWorkingDays)
	if err != nil {
		return settings.Booking{}, fmt.Errorf("store: set booking settings: %w", err)
	}
	return s.Booking(ctx)
}
