package auth

import (
	"errors"
	"fmt"
	"time"
)

var (
	ErrUnauthenticated    = errors.New("not authenticated")               // no/expired/invalid session
	ErrInvalidCredentials = errors.New("invalid employee id or password") // one message for both: no enumeration
	ErrWrongPassword      = errors.New("current password is incorrect")
	ErrForbidden          = errors.New("forbidden")
	ErrNotFound           = errors.New("not found")
	ErrPasswordPolicy     = errors.New("password does not meet the policy")
	// ErrPasswordChangeRequired is reported by middleware for sessions whose
	// user must set a new password before doing anything else.
	ErrPasswordChangeRequired = errors.New("password change required")
)

// RateLimitedError is returned when too many failed attempts were made.
type RateLimitedError struct{ RetryAfter time.Duration }

func (e *RateLimitedError) Error() string {
	return fmt.Sprintf("too many failed attempts, retry in %s", e.RetryAfter.Round(time.Second))
}
