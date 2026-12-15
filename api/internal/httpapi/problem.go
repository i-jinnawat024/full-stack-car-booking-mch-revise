package httpapi

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"time"

	"carbooking/internal/auth"
	"carbooking/internal/booking"
	"carbooking/internal/fleet"
	"carbooking/internal/people"
	"carbooking/internal/platform/apperr"
)

// problem is an RFC 9457 body; `code` values are the ErrorCode enum in openapi.yaml.
type problem struct {
	Type   string       `json:"type,omitempty"`
	Title  string       `json:"title"`
	Status int          `json:"status"`
	Detail string       `json:"detail,omitempty"`
	Code   string       `json:"code"`
	Errors []fieldError `json:"errors,omitempty"`
	// Conflicts accompanies RESOURCE_CONFLICT: who already holds the vehicle or driver.
	Conflicts []conflictJSON `json:"conflicts,omitempty"`

	retryAfter time.Duration // sent as the Retry-After header, not in the body
	internal   bool          // unexpected error: log it, hide the details
}

type conflictJSON struct {
	Resource  string    `json:"resource"`
	BookingID string    `json:"booking_id"`
	BookingNo string    `json:"booking_no"`
	StartAt   time.Time `json:"start_at"`
	EndAt     time.Time `json:"end_at"`
}

type fieldError struct {
	Field   string `json:"field"`
	Message string `json:"message"`
}

func writeProblem(w http.ResponseWriter, p problem) {
	if p.Type == "" {
		p.Type = "about:blank"
	}
	if p.retryAfter > 0 {
		w.Header().Set("Retry-After", strconv.Itoa(int((p.retryAfter+time.Second-1)/time.Second)))
	}
	w.Header().Set("Content-Type", "application/problem+json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(p.Status)
	_ = json.NewEncoder(w).Encode(p)
}

func newProblem(status int, code, title string) problem {
	return problem{Status: status, Code: code, Title: title}
}

// classify turns any error from the domain or auth layers into a problem.
// This is the single place that decides status codes; handlers just return errors.
func classify(err error) problem {
	var ve *booking.ValidationError
	var rl *auth.RateLimitedError
	var rc *booking.ResourceConflictError
	var dup *apperr.DuplicateError
	switch {
	case errors.As(err, &rc):
		p := newProblem(http.StatusConflict, "RESOURCE_CONFLICT", "The vehicle or driver is already booked in that period")
		for _, c := range rc.Conflicts {
			p.Conflicts = append(p.Conflicts, conflictJSON{
				Resource: c.Resource, BookingID: c.BookingID, BookingNo: c.BookingNo,
				StartAt: c.StartAt.UTC(), EndAt: c.EndAt.UTC(),
			})
		}
		return p
	case errors.As(err, &ve):
		p := newProblem(http.StatusBadRequest, "VALIDATION_FAILED", "Request is invalid")
		for _, f := range ve.Fields {
			p.Errors = append(p.Errors, fieldError{Field: f.Field, Message: f.Message})
		}
		return p
	case errors.Is(err, auth.ErrPasswordPolicy):
		p := newProblem(http.StatusBadRequest, "VALIDATION_FAILED", "Request is invalid")
		p.Errors = []fieldError{{Field: "new_password", Message: err.Error()}}
		return p
	case errors.As(err, &rl):
		p := newProblem(http.StatusTooManyRequests, "RATE_LIMITED", "Too many failed attempts")
		p.retryAfter = rl.RetryAfter
		return p

	case errors.Is(err, auth.ErrUnauthenticated), errors.Is(err, auth.ErrInvalidCredentials):
		return newProblem(http.StatusUnauthorized, "UNAUTHENTICATED", "Authentication required or credentials invalid")
	case errors.Is(err, auth.ErrPasswordChangeRequired):
		return newProblem(http.StatusForbidden, "PASSWORD_CHANGE_REQUIRED", "Password must be changed first")
	case errors.Is(err, auth.ErrWrongPassword):
		return newProblem(http.StatusForbidden, "FORBIDDEN", "Current password is incorrect")
	case errors.Is(err, auth.ErrForbidden), errors.Is(err, booking.ErrForbidden):
		return newProblem(http.StatusForbidden, "FORBIDDEN", "You may not do this")
	case errors.Is(err, auth.ErrNotFound), errors.Is(err, booking.ErrNotFound):
		return newProblem(http.StatusNotFound, "NOT_FOUND", "Not found")

	case errors.Is(err, booking.ErrSelfApproval):
		return newProblem(http.StatusUnprocessableEntity, "SELF_APPROVAL", "You cannot decide your own booking")
	case errors.Is(err, booking.ErrBookingTooSoon):
		return newProblem(http.StatusUnprocessableEntity, "BOOKING_TOO_SOON", "Booked too close to the start time")
	case errors.Is(err, booking.ErrStartInPast):
		return newProblem(http.StatusUnprocessableEntity, "START_IN_PAST", "Start time is in the past")
	case errors.Is(err, booking.ErrSeatsExceeded):
		return newProblem(http.StatusUnprocessableEntity, "SEATS_EXCEEDED", "More passengers than seats")
	case errors.Is(err, booking.ErrVehicleUnavailable):
		return newProblem(http.StatusUnprocessableEntity, "VEHICLE_UNAVAILABLE", "Vehicle is not available")
	case errors.Is(err, booking.ErrKMStartReasonRequired):
		return newProblem(http.StatusUnprocessableEntity, "KM_START_REASON_REQUIRED", "A reason is required when km_start differs from the vehicle's odometer")

	case errors.As(err, &dup):
		p := newProblem(http.StatusConflict, "DUPLICATE", "That value is already taken")
		p.Errors = []fieldError{{Field: dup.Field, Message: "already exists"}}
		return p
	case errors.Is(err, apperr.ErrInUse):
		return newProblem(http.StatusConflict, "IN_USE", "It is still in use and cannot be deleted")
	case errors.Is(err, people.ErrSelfLockout):
		return newProblem(http.StatusUnprocessableEntity, "SELF_LOCKOUT", "You cannot deactivate or demote your own account")
	case errors.Is(err, fleet.ErrNotFound), errors.Is(err, people.ErrNotFound):
		return newProblem(http.StatusNotFound, "NOT_FOUND", "Not found")

	case errors.Is(err, booking.ErrVersionConflict):
		return newProblem(http.StatusConflict, "VERSION_CONFLICT", "The booking was changed by someone else; reload it")
	case errors.Is(err, booking.ErrIllegalTransition):
		return newProblem(http.StatusConflict, "ILLEGAL_TRANSITION", "Not allowed in the booking's current status")
	case errors.Is(err, booking.ErrResourceConflict):
		return newProblem(http.StatusConflict, "RESOURCE_CONFLICT", "The vehicle or driver is already booked in that period")
	}
	p := newProblem(http.StatusInternalServerError, "INTERNAL", "Internal error")
	p.internal = true
	return p
}
