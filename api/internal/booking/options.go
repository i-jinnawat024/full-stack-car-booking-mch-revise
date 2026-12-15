package booking

import (
	"context"

	"carbooking/internal/auth"
)

// Reason says why a vehicle or driver cannot be chosen for a booking
// (openapi AssignmentOptions). The values are API codes.
type Reason string

const (
	ReasonUnavailable  Reason = "UNAVAILABLE"   // vehicle is set to unavailable
	ReasonSeatsTooFew  Reason = "SEATS_TOO_FEW" // more passengers than seats
	ReasonTimeConflict Reason = "TIME_CONFLICT" // held by another assigned booking at the same time
)

// CandidateVehicle is a vehicle plus the one fact only the database can answer:
// whether another assigned booking holds it during the period.
type CandidateVehicle struct {
	ID, Plate, Type string
	Seats           int
	Available       bool
	LastOdometer    Odometer
	Busy            bool
}

// CandidateDriver is an active driver, with the same Busy flag.
type CandidateDriver struct {
	ID, Name string
	Busy     bool
}

// Candidates is what a Reader returns for one booking: every vehicle and every
// active driver, ordered (vehicles by plate, drivers by name). "Busy" means
// another booking in status assigned overlaps this booking's period (the
// booking itself does not count, so a reassignment is not blocked by itself).
type Candidates struct {
	Vehicles []CandidateVehicle
	Drivers  []CandidateDriver
}

type VehicleOption struct {
	CandidateVehicle
	Reasons []Reason // never nil
}

func (o VehicleOption) Selectable() bool { return len(o.Reasons) == 0 }

type DriverOption struct {
	CandidateDriver
	Reasons []Reason // never nil
}

func (o DriverOption) Selectable() bool { return len(o.Reasons) == 0 }

type AssignmentOptions struct {
	Vehicles []VehicleOption
	Drivers  []DriverOption
}

// VehicleReasons applies the same rules as Assign (seats, availability) plus the
// time conflict the database enforces, so an option marked selectable is one
// Assign would accept, barring a race with another admin.
func VehicleReasons(b Booking, v CandidateVehicle) []Reason {
	out := []Reason{}
	if !v.Available {
		out = append(out, ReasonUnavailable)
	}
	if len(b.Passengers) > v.Seats { // the driver does not count as a passenger
		out = append(out, ReasonSeatsTooFew)
	}
	if v.Busy {
		out = append(out, ReasonTimeConflict)
	}
	return out
}

// AssignmentOptions lists the vehicles and drivers for a booking that is
// waiting for, or already has, an assignment. It requires the right to assign:
// ErrForbidden for non-admins, ErrIllegalTransition for any other status,
// ErrNotFound for a booking that does not exist.
func (q *Queries) AssignmentOptions(ctx context.Context, p auth.Principal, id string) (AssignmentOptions, error) {
	b, err := q.r.Get(ctx, id)
	if err != nil {
		return AssignmentOptions{}, err
	}
	if !CanView(p, b) {
		return AssignmentOptions{}, ErrNotFound
	}
	if err := Check(p, b, ActionAssign, q.clock.Now()); err != nil {
		return AssignmentOptions{}, err
	}
	c, err := q.r.Candidates(ctx, id)
	if err != nil {
		return AssignmentOptions{}, err
	}
	out := AssignmentOptions{Vehicles: make([]VehicleOption, len(c.Vehicles)), Drivers: make([]DriverOption, len(c.Drivers))}
	for i, v := range c.Vehicles {
		out.Vehicles[i] = VehicleOption{CandidateVehicle: v, Reasons: VehicleReasons(b, v)}
	}
	for i, d := range c.Drivers {
		r := []Reason{}
		if d.Busy {
			r = append(r, ReasonTimeConflict)
		}
		out.Drivers[i] = DriverOption{CandidateDriver: d, Reasons: r}
	}
	return out, nil
}
