package booking

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"carbooking/internal/auth"
)

// Clock is declared here, by its consumer; platform/clock.System implements it.
type Clock interface{ Now() time.Time }

// Store runs a function inside one database transaction.
type Store interface {
	InTx(ctx context.Context, fn func(Tx) error) error
}

// Tx is what the use cases need from the database, nothing more.
// Implementations must:
//   - Update: apply `WHERE id = $1 AND version = $2`; zero rows -> ErrVersionConflict;
//     translate SQLSTATE 23P01 (exclusion violation) -> ErrResourceConflict;
//     store empty ApproverID/Assignment/Completion as NULL; return the stored row
//     (the DB trigger bumps version and updated_at).
//   - Get: return the requester's current role in Booking.Requester.Role.
type Tx interface {
	Get(ctx context.Context, id string) (Booking, error) // ErrNotFound if missing
	Insert(ctx context.Context, b Booking) (Booking, error)
	Update(ctx context.Context, b Booking, expectedVersion int) (Booking, error)
	AddEvent(ctx context.Context, e Event) error
}

type Vehicle struct {
	ID           string
	Plate        string
	Seats        int
	Available    bool
	LastOdometer Odometer
}

type Driver struct{ ID, Name string }

// Directory is read-only reference data. Each method returns ErrNotFound when
// the row is missing (or, for Driver, is not an active user with role driver).
type Directory interface {
	Requester(ctx context.Context, userID string) (Requester, error)
	Vehicle(ctx context.Context, id string) (Vehicle, error)
	Driver(ctx context.Context, id string) (Driver, error)
	MinLeadWorkingDays(ctx context.Context) (int, error)
	// Conflicts lists the other assigned bookings that overlap booking bookingID
	// and hold vehicleID or driverID. Used only to explain an ErrResourceConflict.
	Conflicts(ctx context.Context, bookingID, vehicleID, driverID string) ([]Conflict, error)
}

type Service struct {
	store Store
	dir   Directory
	clock Clock
}

func NewService(store Store, dir Directory, clock Clock) *Service {
	return &Service{store: store, dir: dir, clock: clock}
}

// Changes is a partial edit: nil fields are left alone.
type Changes struct {
	Purpose       *string
	Origin        *string
	Destination   *string
	StartAt       *time.Time
	EndAt         *time.Time
	Passengers    *[]string
	Overtime      *Overtime
	ContactMobile *string
}

func (c Changes) empty() bool { return c == Changes{} }

func (c Changes) apply(b *Booking) error {
	if c.Purpose != nil {
		b.Purpose = *c.Purpose
	}
	if c.Origin != nil {
		b.Origin = *c.Origin
	}
	if c.Destination != nil {
		b.Destination = *c.Destination
	}
	if c.StartAt != nil {
		b.StartAt = *c.StartAt
	}
	if c.EndAt != nil {
		b.EndAt = *c.EndAt
	}
	if c.Passengers != nil {
		b.Passengers = append([]string(nil), *c.Passengers...)
	}
	if c.Overtime != nil {
		b.Overtime = *c.Overtime
	}
	if c.ContactMobile != nil {
		if !validMobile(*c.ContactMobile) {
			return validationErr("contact_mobile", "must be 10 digits")
		}
		b.Requester.Mobile = *c.ContactMobile
	}
	return nil
}

// ---------------------------------------------------------------- create

type CreateInput struct {
	Details
	ContactMobile string // optional; defaults to the profile mobile
}

// Create submits a new booking (status pending_approval).
func (s *Service) Create(ctx context.Context, p auth.Principal, in CreateInput) (Booking, error) {
	if err := in.Details.Validate(); err != nil {
		return Booking{}, err
	}
	now := s.clock.Now()
	if err := s.checkStart(ctx, now, in.StartAt); err != nil {
		return Booking{}, err
	}
	req, err := s.dir.Requester(ctx, p.UserID)
	if err != nil {
		return Booking{}, err
	}
	if in.ContactMobile != "" {
		if !validMobile(in.ContactMobile) {
			return Booking{}, validationErr("contact_mobile", "must be 10 digits")
		}
		req.Mobile = in.ContactMobile
	}
	var out Booking
	err = s.store.InTx(ctx, func(tx Tx) error {
		saved, err := tx.Insert(ctx, Booking{
			Status:    StatusPendingApproval,
			Requester: req,
			Details:   in.Details,
		})
		if err != nil {
			return err
		}
		out = saved
		return tx.AddEvent(ctx, s.event(p, saved.ID, EventSubmitted, "", StatusPendingApproval, "", now))
	})
	return out, err
}

// ---------------------------------------------------------------- commands

// Update edits details while pending_approval / fleet_rejected (owner only).
func (s *Service) Update(ctx context.Context, p auth.Principal, id string, version int, c Changes) (Booking, error) {
	return s.run(ctx, p, id, version, ActionEdit, func(b *Booking, now time.Time) (EventType, string, error) {
		if c.empty() {
			return "", "", validationErr("changes", "nothing to change")
		}
		oldStart := b.StartAt
		if err := c.apply(b); err != nil {
			return "", "", err
		}
		if err := b.Details.Validate(); err != nil {
			return "", "", err
		}
		if !b.StartAt.Equal(oldStart) {
			if err := s.checkStart(ctx, now, b.StartAt); err != nil {
				return "", "", err
			}
		}
		return EventEdited, "", nil
	})
}

// Approve: pending_approval -> approved.
func (s *Service) Approve(ctx context.Context, p auth.Principal, id string, version int, note string) (Booking, error) {
	return s.run(ctx, p, id, version, ActionApprove, func(b *Booking, now time.Time) (EventType, string, error) {
		b.Status = StatusApproved
		b.ApproverID, b.ApproverName, b.ApprovedAt = p.UserID, p.Name, now
		return EventApproved, note, nil
	})
}

// Reject: pending_approval -> rejected, or approved -> rejected (withdrawal,
// only before assignment). A note is mandatory. `rejected` is final.
func (s *Service) Reject(ctx context.Context, p auth.Principal, id string, version int, note string) (Booking, error) {
	return s.run(ctx, p, id, version, ActionReject, func(b *Booking, now time.Time) (EventType, string, error) {
		if strings.TrimSpace(note) == "" {
			return "", "", validationErr("note", "required")
		}
		b.Status = StatusRejected
		b.ApproverID, b.ApproverName, b.ApprovedAt = "", "", time.Time{} // who decided is in the event
		return EventRejected, note, nil
	})
}

// FleetReject: approved -> fleet_rejected. The requester edits and resubmits.
func (s *Service) FleetReject(ctx context.Context, p auth.Principal, id string, version int, note string) (Booking, error) {
	return s.run(ctx, p, id, version, ActionFleetReject, func(b *Booking, now time.Time) (EventType, string, error) {
		if strings.TrimSpace(note) == "" {
			return "", "", validationErr("note", "required")
		}
		b.Status = StatusFleetRejected
		return EventFleetRejected, note, nil
	})
}

// Resubmit: fleet_rejected -> pending_approval, optionally with changes. The
// earlier approval is discarded and the same time rules as Create apply.
func (s *Service) Resubmit(ctx context.Context, p auth.Principal, id string, version int, c *Changes) (Booking, error) {
	return s.run(ctx, p, id, version, ActionResubmit, func(b *Booking, now time.Time) (EventType, string, error) {
		if c != nil && !c.empty() {
			if err := c.apply(b); err != nil {
				return "", "", err
			}
		}
		if err := b.Details.Validate(); err != nil {
			return "", "", err
		}
		if err := s.checkStart(ctx, now, b.StartAt); err != nil {
			return "", "", err
		}
		b.Status = StatusPendingApproval
		b.ApproverID, b.ApproverName, b.ApprovedAt = "", "", time.Time{}
		return EventResubmitted, "", nil
	})
}

type AssignInput struct {
	Version   int
	VehicleID string
	DriverID  string
}

// Assign: approved -> assigned, or assigned -> assigned (reassign).
//
// Seats and availability are checked here for a friendly error; the DB repeats
// them in a trigger and also forbids overlapping bookings of the same vehicle or
// driver (the store maps that to ErrResourceConflict).
func (s *Service) Assign(ctx context.Context, p auth.Principal, id string, in AssignInput) (Booking, error) {
	b, err := s.assign(ctx, p, id, in)
	if errors.Is(err, ErrResourceConflict) {
		// The transaction is rolled back; look up who is in the way. If that
		// fails, the plain error is still correct, just less helpful.
		if cs, cerr := s.dir.Conflicts(ctx, id, in.VehicleID, in.DriverID); cerr == nil && len(cs) > 0 {
			return Booking{}, &ResourceConflictError{Conflicts: cs}
		}
	}
	return b, err
}

func (s *Service) assign(ctx context.Context, p auth.Principal, id string, in AssignInput) (Booking, error) {
	return s.run(ctx, p, id, in.Version, ActionAssign, func(b *Booking, now time.Time) (EventType, string, error) {
		v, err := s.dir.Vehicle(ctx, in.VehicleID)
		if err != nil {
			return "", "", notFoundAsInvalid(err, "vehicle_id")
		}
		d, err := s.dir.Driver(ctx, in.DriverID)
		if err != nil {
			return "", "", notFoundAsInvalid(err, "driver_id")
		}
		if !v.Available {
			return "", "", ErrVehicleUnavailable
		}
		if len(b.Passengers) > v.Seats { // the driver does not count as a passenger
			return "", "", ErrSeatsExceeded
		}
		typ := EventAssigned
		if b.Status == StatusAssigned {
			typ = EventReassigned
		}
		b.Status = StatusAssigned
		b.Assignment = &Assignment{
			VehicleID: v.ID, VehiclePlate: v.Plate,
			DriverID: d.ID, DriverName: d.Name,
			FleetAdminID: p.UserID, FleetAdminName: p.Name,
			AssignedAt: now,
		}
		return typ, "", nil
	})
}

// Cancel: any live status -> cancelled, before the trip starts. An assignment
// is cleared, which releases the vehicle and driver.
func (s *Service) Cancel(ctx context.Context, p auth.Principal, id string, version int, note string) (Booking, error) {
	return s.run(ctx, p, id, version, ActionCancel, func(b *Booking, now time.Time) (EventType, string, error) {
		b.Status = StatusCancelled
		b.Assignment = nil
		return EventCancelled, note, nil
	})
}

type CompleteInput struct {
	Version       int
	KMStart       Odometer
	KMEnd         Odometer
	KMStartReason string
}

// Complete: assigned -> completed with odometer readings. KMStart defaults to
// the vehicle's last odometer; any other value needs a reason.
func (s *Service) Complete(ctx context.Context, p auth.Principal, id string, in CompleteInput) (Booking, error) {
	return s.run(ctx, p, id, in.Version, ActionComplete, func(b *Booking, now time.Time) (EventType, string, error) {
		if b.Assignment == nil {
			return "", "", fmt.Errorf("booking: internal error: %s has no assignment", b.ID)
		}
		v, err := s.dir.Vehicle(ctx, b.Assignment.VehicleID)
		if err != nil {
			return "", "", err
		}
		switch {
		case in.KMStart < 0:
			return "", "", validationErr("km_start", "must not be negative")
		case in.KMEnd <= in.KMStart:
			return "", "", validationErr("km_end", "must be greater than km_start")
		case in.KMStart != v.LastOdometer && strings.TrimSpace(in.KMStartReason) == "":
			return "", "", ErrKMStartReasonRequired
		}
		b.Status = StatusCompleted
		b.Completion = &Completion{
			KMStart: in.KMStart, KMStartExpected: v.LastOdometer,
			KMStartReason: strings.TrimSpace(in.KMStartReason),
			KMEnd:         in.KMEnd, CompletedAt: now,
		}
		return EventCompleted, "", nil
	})
}

// ---------------------------------------------------------------- plumbing

// run is the one pipeline every command goes through:
//
//	load -> may p see it? -> may p do this? -> is the version current?
//	-> is the status right? -> mutate -> save (version-guarded) -> audit event
//
// The order decides which error wins; e.g. someone who cannot see the booking
// learns nothing, and someone without the right is not told its status.
func (s *Service) run(
	ctx context.Context, p auth.Principal, id string, version int, a Action,
	mutate func(b *Booking, now time.Time) (EventType, string, error),
) (Booking, error) {
	var out Booking
	err := s.store.InTx(ctx, func(tx Tx) error {
		b, err := tx.Get(ctx, id)
		if err != nil {
			return err
		}
		if !CanView(p, b) {
			return ErrNotFound
		}
		if err := checkPermission(p, b, a); err != nil {
			return err
		}
		if b.Version != version {
			return ErrVersionConflict
		}
		now := s.clock.Now()
		if err := checkState(b, a, now); err != nil {
			return err
		}

		from := b.Status
		typ, note, err := mutate(&b, now)
		if err != nil {
			return err
		}
		// Belt and braces: a bug in a mutate func must not skip the state machine.
		if b.Status != from && !CanTransition(from, b.Status) {
			return fmt.Errorf("booking: internal error: %s -> %s is not an allowed transition", from, b.Status)
		}

		saved, err := tx.Update(ctx, b, version)
		if err != nil {
			return err
		}
		out = saved
		return tx.AddEvent(ctx, s.event(p, id, typ, from, saved.Status, note, now))
	})
	if err != nil {
		return Booking{}, err
	}
	return out, nil
}

func (s *Service) checkStart(ctx context.Context, now, start time.Time) error {
	lead, err := s.dir.MinLeadWorkingDays(ctx)
	if err != nil {
		return err
	}
	return CheckStart(now, start, lead)
}

func (s *Service) event(p auth.Principal, bookingID string, t EventType, from, to Status, note string, at time.Time) Event {
	return Event{
		BookingID: bookingID, Type: t, From: from, To: to,
		ActorID: p.UserID, ActorName: p.Name, Note: strings.TrimSpace(note), At: at,
	}
}

// notFoundAsInvalid turns "no such vehicle/driver" into a 400-style error on the
// offending field, since the booking itself was found.
func notFoundAsInvalid(err error, field string) error {
	if errors.Is(err, ErrNotFound) {
		return validationErr(field, "not found")
	}
	return err
}
