package store

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"carbooking/internal/auth"
	"carbooking/internal/booking"
)

// Directory reads run on the pool (outside the command's transaction): they are
// reference data, and the DB re-checks everything that matters at write time
// (vehicle availability and seats in booking_guard, overlaps by exclusion constraint).

// Requester returns the active user's current profile, used for the snapshot
// stored on a new booking. Organisation name = organizations.name (full name).
func (s *Store) Requester(ctx context.Context, userID string) (booking.Requester, error) {
	var r booking.Requester
	var role string
	err := s.pool.QueryRow(ctx, `
		SELECT u.id::text, u.first_name || ' ' || u.last_name, o.id::text, o.name, u.mobile_number, u.role::text
		FROM users u JOIN organizations o ON o.id = u.organization_id
		WHERE u.id = $1::uuid AND u.is_active`, userID).
		Scan(&r.ID, &r.Name, &r.OrgID, &r.OrgName, &r.Mobile, &role)
	if err != nil {
		return booking.Requester{}, mapErr("requester", err)
	}
	r.Role = auth.Role(role)
	return r, nil
}

func (s *Store) Vehicle(ctx context.Context, id string) (booking.Vehicle, error) {
	var v booking.Vehicle
	var odo int64
	err := s.pool.QueryRow(ctx, `
		SELECT id::text, plate, seats, status = 'available', (last_odometer * 100)::bigint
		FROM vehicles WHERE id = $1::uuid`, id).
		Scan(&v.ID, &v.Plate, &v.Seats, &v.Available, &odo)
	if err != nil {
		return booking.Vehicle{}, mapErr("vehicle", err)
	}
	v.LastOdometer = booking.Odometer(odo)
	return v, nil
}

// Driver returns an active user whose role is driver.
func (s *Store) Driver(ctx context.Context, id string) (booking.Driver, error) {
	var d booking.Driver
	err := s.pool.QueryRow(ctx, `
		SELECT id::text, first_name || ' ' || last_name
		FROM users WHERE id = $1::uuid AND role = 'driver' AND is_active`, id).
		Scan(&d.ID, &d.Name)
	if err != nil {
		return booking.Driver{}, mapErr("driver", err)
	}
	return d, nil
}

// MinLeadWorkingDays reads app_settings 'booking.min_lead' ({"working_days": N}).
// A missing setting is an error, not a silent default: it is seeded by the initial migration.
func (s *Store) MinLeadWorkingDays(ctx context.Context) (int, error) {
	var n *int
	err := s.pool.QueryRow(ctx,
		`SELECT (value ->> 'working_days')::int FROM app_settings WHERE key = 'booking.min_lead'`).Scan(&n)
	if err != nil || n == nil || *n < 0 {
		if err == nil {
			err = fmt.Errorf("booking.min_lead has no valid working_days")
		}
		return 0, fmt.Errorf("store: min lead setting: %w", err)
	}
	return *n, nil
}

// Conflicts returns the other assigned bookings that overlap booking bookingID and
// hold vehicleID or driverID: the same rule the exclusion constraints enforce
// (assigned only, ranges half-open). At most 20 rows.
func (s *Store) Conflicts(ctx context.Context, bookingID, vehicleID, driverID string) ([]booking.Conflict, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT r.resource, o.id::text, o.booking_no, o.start_at, o.end_at
		FROM bookings b
		CROSS JOIN LATERAL (VALUES ('vehicle', $2::uuid), ('driver', $3::uuid)) AS r(resource, resource_id)
		JOIN bookings o ON o.id <> b.id AND o.status = 'assigned' AND o.during && b.during
		               AND ((r.resource = 'vehicle' AND o.vehicle_id = r.resource_id)
		                 OR (r.resource = 'driver'  AND o.driver_id  = r.resource_id))
		WHERE b.id = $1::uuid
		ORDER BY r.resource, o.start_at
		LIMIT 20`, bookingID, vehicleID, driverID)
	if err != nil {
		return nil, mapErr("conflicts", err)
	}
	defer rows.Close()
	var out []booking.Conflict
	for rows.Next() {
		var c booking.Conflict
		if err := rows.Scan(&c.Resource, &c.BookingID, &c.BookingNo, &c.StartAt, &c.EndAt); err != nil {
			return nil, mapErr("conflicts", err)
		}
		out = append(out, c)
	}
	return out, mapErr("conflicts", rows.Err())
}

// Candidates implements booking.Reader.Candidates. "Busy" uses the same
// predicate as the exclusion constraint on bookings (assigned bookings whose
// `during` overlaps), so an option reported free is one the constraint accepts.
// Both lists come from one snapshot.
func (s *Store) Candidates(ctx context.Context, bookingID string) (booking.Candidates, error) {
	var out booking.Candidates
	err := pgx.BeginTxFunc(ctx, s.pool, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		var one int
		if err := tx.QueryRow(ctx, `SELECT 1 FROM bookings WHERE id = $1::uuid`, bookingID).Scan(&one); err != nil {
			return err
		}
		vrows, err := tx.Query(ctx, `
			SELECT v.id::text, v.plate, v.vehicle_type, v.seats, v.status = 'available', (v.last_odometer * 100)::bigint,
			       EXISTS (SELECT 1 FROM bookings o, bookings b
			               WHERE b.id = $1::uuid AND o.id <> b.id AND o.status = 'assigned'
			                 AND o.vehicle_id = v.id AND o.during && b.during)
			FROM vehicles v ORDER BY v.plate`, bookingID)
		if err != nil {
			return err
		}
		defer vrows.Close()
		out.Vehicles = []booking.CandidateVehicle{}
		for vrows.Next() {
			var v booking.CandidateVehicle
			var odo int64
			if err := vrows.Scan(&v.ID, &v.Plate, &v.Type, &v.Seats, &v.Available, &odo, &v.Busy); err != nil {
				return err
			}
			v.LastOdometer = booking.Odometer(odo)
			out.Vehicles = append(out.Vehicles, v)
		}
		if err := vrows.Err(); err != nil {
			return err
		}
		vrows.Close()
		drows, err := tx.Query(ctx, `
			SELECT u.id::text, u.first_name || ' ' || u.last_name,
			       EXISTS (SELECT 1 FROM bookings o, bookings b
			               WHERE b.id = $1::uuid AND o.id <> b.id AND o.status = 'assigned'
			                 AND o.driver_id = u.id AND o.during && b.during)
			FROM users u WHERE u.role = 'driver' AND u.is_active
			ORDER BY u.first_name, u.last_name, u.employee_id`, bookingID)
		if err != nil {
			return err
		}
		defer drows.Close()
		out.Drivers = []booking.CandidateDriver{}
		for drows.Next() {
			var d booking.CandidateDriver
			if err := drows.Scan(&d.ID, &d.Name, &d.Busy); err != nil {
				return err
			}
			out.Drivers = append(out.Drivers, d)
		}
		return drows.Err()
	})
	if err != nil {
		return booking.Candidates{}, mapErr("candidates", err)
	}
	return out, nil
}

// Calendar implements booking.Reader.Calendar. The range test is the same
// half-open overlap the exclusion constraint uses (`during && [from, to)`).
func (s *Store) Calendar(ctx context.Context, from, to time.Time) ([]booking.CalendarEntry, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id::text, booking_no, status::text, start_at, end_at, purpose, requester_name, requester_org_name
		FROM bookings
		WHERE status IN ('approved', 'assigned') AND during && tstzrange($1, $2, '[)')
		ORDER BY start_at, id`, from, to)
	if err != nil {
		return nil, mapErr("calendar", err)
	}
	defer rows.Close()
	out := []booking.CalendarEntry{}
	for rows.Next() {
		var e booking.CalendarEntry
		var st string
		if err := rows.Scan(&e.BookingID, &e.BookingNo, &st, &e.StartAt, &e.EndAt, &e.Purpose, &e.RequesterName, &e.OrgName); err != nil {
			return nil, mapErr("calendar", err)
		}
		e.Status = booking.Status(st)
		out = append(out, e)
	}
	return out, mapErr("calendar", rows.Err())
}

// Dashboard implements booking.Reader.Dashboard in one statement, so the four
// numbers come from one snapshot. "Overlaps the day" and "covers now" use the
// same half-open `during` range as the exclusion constraint.
func (s *Store) Dashboard(ctx context.Context, dayStart, dayEnd, now time.Time) (booking.DashboardCounts, error) {
	var c booking.DashboardCounts
	err := s.pool.QueryRow(ctx, `
		SELECT
		  (SELECT count(*) FROM bookings WHERE status = 'assigned' AND during && tstzrange($1::timestamptz, $2::timestamptz, '[)')),
		  (SELECT count(*) FROM vehicles),
		  (SELECT count(DISTINCT vehicle_id) FROM bookings WHERE status = 'assigned' AND during @> $3::timestamptz),
		  (SELECT count(*) FROM vehicles WHERE status = 'unavailable')`,
		dayStart, dayEnd, now).Scan(&c.BookingsToday, &c.VehiclesTotal, &c.VehiclesInUseNow, &c.VehiclesUnavailable)
	if err != nil {
		return booking.DashboardCounts{}, mapErr("dashboard", err)
	}
	return c, nil
}
