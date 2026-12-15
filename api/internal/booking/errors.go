package booking

import (
	"errors"
	"time"

	"carbooking/internal/platform/apperr"
)

// Sentinel errors. httpapi maps each one to a status code and an `code` of the
// problem+json body (see openapi.yaml ErrorCode); the domain never mentions HTTP.
var (
	ErrNotFound              = errors.New("not found")                    // NOT_FOUND (also: caller may not see it)
	ErrForbidden             = errors.New("forbidden")                    // FORBIDDEN
	ErrSelfApproval          = errors.New("cannot decide own booking")    // SELF_APPROVAL
	ErrVersionConflict       = errors.New("booking was modified")         // VERSION_CONFLICT
	ErrIllegalTransition     = errors.New("action not allowed in status") // ILLEGAL_TRANSITION
	ErrBookingTooSoon        = errors.New("booked too close to start")    // BOOKING_TOO_SOON
	ErrStartInPast           = errors.New("start time is in the past")    // START_IN_PAST
	ErrSeatsExceeded         = errors.New("passengers exceed seats")      // SEATS_EXCEEDED
	ErrVehicleUnavailable    = errors.New("vehicle unavailable")          // VEHICLE_UNAVAILABLE
	ErrKMStartReasonRequired = errors.New("km_start differs from suggestion; reason required")
	// ErrResourceConflict is returned by the store when Postgres rejects an
	// assignment with SQLSTATE 23P01 (vehicle or driver already booked).
	ErrResourceConflict = errors.New("vehicle or driver already booked in that period") // RESOURCE_CONFLICT
)

// FieldError and ValidationError are shared with the other domain packages;
// see apperr. They stay available under their booking names.
type (
	FieldError      = apperr.Field
	ValidationError = apperr.ValidationError
)

func validationErr(field, msg string) error { return apperr.Invalid(field, msg) }

// Conflict is one assigned booking that overlaps the requested period and uses
// the same vehicle or driver (openapi ResourceConflict).
type Conflict struct {
	Resource  string // "vehicle" or "driver"
	BookingID string
	BookingNo string
	StartAt   time.Time
	EndAt     time.Time
}

// ResourceConflictError is ErrResourceConflict plus who is in the way, so the
// UI can say which booking holds the vehicle. errors.Is(err, ErrResourceConflict) holds.
type ResourceConflictError struct{ Conflicts []Conflict }

func (e *ResourceConflictError) Error() string { return ErrResourceConflict.Error() }
func (e *ResourceConflictError) Unwrap() error { return ErrResourceConflict }
