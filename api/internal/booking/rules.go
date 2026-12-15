package booking

import (
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// Bangkok is a fixed UTC+7 zone: Thailand has no daylight saving, and this
// avoids depending on tzdata being present in a minimal container image.
var Bangkok = time.FixedZone("ICT", 7*60*60)

// CheckStart enforces the two time rules at submission:
//   - start must not be in the past (START_IN_PAST);
//   - at least minLeadWorkingDays working days must lie between today and the
//     start date (BOOKING_TOO_SOON).
//
// "Working day" = Monday–Friday in Bangkok time. There is no holiday calendar
// yet; add one here when it exists.
func CheckStart(now, start time.Time, minLeadWorkingDays int) error {
	if start.Before(now) {
		return ErrStartInPast
	}
	if WorkingDaysBetween(now, start) < minLeadWorkingDays {
		return ErrBookingTooSoon
	}
	return nil
}

// WorkingDaysBetween counts the Mon–Fri calendar days (Bangkok) that are after
// from's date and up to and including to's date. Example: from Monday, to
// Tuesday -> 1; from Friday, to Saturday -> 0; from Friday, to Monday -> 1.
func WorkingDaysBetween(from, to time.Time) int {
	start, end := dateOf(from), dateOf(to)
	n := 0
	for d := start.AddDate(0, 0, 1); !d.After(end); d = d.AddDate(0, 0, 1) {
		if wd := d.Weekday(); wd != time.Saturday && wd != time.Sunday {
			n++
		}
	}
	return n
}

func dateOf(t time.Time) time.Time {
	y, m, d := t.In(Bangkok).Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

var mobileRE = regexp.MustCompile(`^[0-9]{10}$`)

// Limits mirror the openapi schema and the DB checks.
const (
	maxPassengers = 50
	maxPurpose    = 500
	maxPlace      = 300
	maxName       = 200
	maxOvertime   = 1000
)

// Validate checks the shape of the details (not time-vs-now rules, which need
// a clock and the lead-time setting: see CheckStart).
func (d Details) Validate() error {
	var errs []FieldError
	add := func(field, msg string) { errs = append(errs, FieldError{Field: field, Message: msg}) }
	required := func(field, v string, max int) {
		switch n := utf8.RuneCountInString(strings.TrimSpace(v)); {
		case n == 0:
			add(field, "required")
		case utf8.RuneCountInString(v) > max:
			add(field, "too long")
		}
	}
	required("purpose", d.Purpose, maxPurpose)
	required("origin", d.Origin, maxPlace)
	required("destination", d.Destination, maxPlace)
	if d.StartAt.IsZero() {
		add("start_at", "required")
	}
	if d.EndAt.IsZero() {
		add("end_at", "required")
	} else if !d.StartAt.IsZero() && !d.EndAt.After(d.StartAt) {
		add("end_at", "must be after start_at")
	}
	if n := len(d.Passengers); n < 1 || n > maxPassengers {
		add("passengers", "must have 1 to 50 names")
	}
	for i, name := range d.Passengers {
		if strings.TrimSpace(name) == "" {
			add("passengers["+strconv.Itoa(i)+"]", "must not be empty")
		} else if utf8.RuneCountInString(name) > maxName {
			add("passengers["+strconv.Itoa(i)+"]", "too long")
		}
	}
	if d.Overtime.Requested && strings.TrimSpace(d.Overtime.Detail) == "" {
		add("overtime_compensation.detail", "required when requested")
	}
	if utf8.RuneCountInString(d.Overtime.Detail) > maxOvertime {
		add("overtime_compensation.detail", "too long")
	}
	if len(errs) > 0 {
		return &ValidationError{Fields: errs}
	}
	return nil
}

func validMobile(s string) bool { return mobileRE.MatchString(s) }
