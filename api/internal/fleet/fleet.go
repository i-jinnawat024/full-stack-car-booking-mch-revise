// Package fleet manages the vehicles an administrator can assign to bookings:
// listing, adding, editing and removing them. Only administrators may use it.
// (Booking an assigned vehicle is the booking package's business; it reads
// vehicles through its own small Directory interface.)
package fleet

import (
	"context"
	"errors"
	"strings"
	"unicode/utf8"

	"carbooking/internal/auth"
	"carbooking/internal/booking"
	"carbooking/internal/platform/apperr"
)

// ErrNotFound: no such vehicle (also for a malformed id).
var ErrNotFound = errors.New("vehicle not found")

// Status mirrors the vehicle_status enum.
type Status string

const (
	StatusAvailable   Status = "available"
	StatusUnavailable Status = "unavailable"
)

func validStatus(s Status) bool { return s == StatusAvailable || s == StatusUnavailable }

// Limits mirror openapi (VehicleCreate) and the column types.
const (
	maxPlate   = 20
	maxType    = 100
	maxSeats   = 100
	maxSearch  = 100
	maxOdoHund = 99_999_999_99 // numeric(10,2)
)

type Vehicle struct {
	ID           string
	Plate        string
	Type         string
	Seats        int
	Status       Status
	LastOdometer booking.Odometer
}

type NewVehicle struct {
	Plate        string
	Type         string
	Seats        int
	Status       Status           // empty = available
	LastOdometer booking.Odometer // 0 = brand new
}

// Changes is a partial edit: nil fields are left alone. The odometer is not
// editable here: it moves only when a booking is completed.
type Changes struct {
	Plate  *string
	Type   *string
	Seats  *int
	Status *Status
}

func (c Changes) empty() bool { return c == Changes{} }

type Filter struct {
	Search string // plate or type, case-insensitive substring
	Status Status // empty = any
}

// Store is implemented by the Postgres adapter.
//   - Get, Update, Delete return ErrNotFound for a missing vehicle.
//   - Create and Update return *apperr.DuplicateError{Field: "plate"} for a taken plate.
//   - Delete returns apperr.ErrInUse while any booking references the vehicle.
type Store interface {
	List(ctx context.Context, f Filter) ([]Vehicle, error) // ordered by plate
	Get(ctx context.Context, id string) (Vehicle, error)
	Create(ctx context.Context, v NewVehicle) (Vehicle, error)
	Update(ctx context.Context, id string, c Changes) (Vehicle, error)
	Delete(ctx context.Context, id string) error
}

type Service struct{ store Store }

func NewService(store Store) *Service { return &Service{store: store} }

func requireAdmin(p auth.Principal) error {
	if p.Role != auth.RoleAdmin {
		return auth.ErrForbidden
	}
	return nil
}

func (s *Service) List(ctx context.Context, p auth.Principal, f Filter) ([]Vehicle, error) {
	if err := requireAdmin(p); err != nil {
		return nil, err
	}
	f.Search = strings.TrimSpace(f.Search)
	var v apperr.Collector
	if utf8.RuneCountInString(f.Search) > maxSearch {
		v.Add("q", "too long")
	}
	if f.Status != "" && !validStatus(f.Status) {
		v.Add("status", "must be available or unavailable")
	}
	if err := v.Err(); err != nil {
		return nil, err
	}
	return s.store.List(ctx, f)
}

func (s *Service) Get(ctx context.Context, p auth.Principal, id string) (Vehicle, error) {
	if err := requireAdmin(p); err != nil {
		return Vehicle{}, err
	}
	if !apperr.IsUUID(id) {
		return Vehicle{}, ErrNotFound
	}
	return s.store.Get(ctx, id)
}

func (s *Service) Create(ctx context.Context, p auth.Principal, in NewVehicle) (Vehicle, error) {
	if err := requireAdmin(p); err != nil {
		return Vehicle{}, err
	}
	in.Plate, in.Type = strings.TrimSpace(in.Plate), strings.TrimSpace(in.Type)
	if in.Status == "" {
		in.Status = StatusAvailable
	}
	var v apperr.Collector
	checkPlate(&v, in.Plate)
	checkType(&v, in.Type)
	checkSeats(&v, in.Seats)
	if !validStatus(in.Status) {
		v.Add("status", "must be available or unavailable")
	}
	if in.LastOdometer < 0 || in.LastOdometer > maxOdoHund {
		v.Add("last_odometer", "must be between 0 and 99999999.99")
	}
	if err := v.Err(); err != nil {
		return Vehicle{}, err
	}
	return s.store.Create(ctx, in)
}

func (s *Service) Update(ctx context.Context, p auth.Principal, id string, c Changes) (Vehicle, error) {
	if err := requireAdmin(p); err != nil {
		return Vehicle{}, err
	}
	if !apperr.IsUUID(id) {
		return Vehicle{}, ErrNotFound
	}
	if c.empty() {
		return Vehicle{}, apperr.Invalid("changes", "nothing to change")
	}
	var v apperr.Collector
	if c.Plate != nil {
		t := strings.TrimSpace(*c.Plate)
		c.Plate = &t
		checkPlate(&v, t)
	}
	if c.Type != nil {
		t := strings.TrimSpace(*c.Type)
		c.Type = &t
		checkType(&v, t)
	}
	if c.Seats != nil {
		checkSeats(&v, *c.Seats)
	}
	if c.Status != nil && !validStatus(*c.Status) {
		v.Add("status", "must be available or unavailable")
	}
	if err := v.Err(); err != nil {
		return Vehicle{}, err
	}
	return s.store.Update(ctx, id, c)
}

// Delete removes a vehicle nobody has ever been assigned. A vehicle with history
// is kept: set it to unavailable instead (the store reports apperr.ErrInUse).
func (s *Service) Delete(ctx context.Context, p auth.Principal, id string) error {
	if err := requireAdmin(p); err != nil {
		return err
	}
	if !apperr.IsUUID(id) {
		return ErrNotFound
	}
	return s.store.Delete(ctx, id)
}

func checkPlate(v *apperr.Collector, s string) {
	switch n := utf8.RuneCountInString(s); {
	case n == 0:
		v.Add("plate", "required")
	case n > maxPlate:
		v.Add("plate", "too long")
	}
}

func checkType(v *apperr.Collector, s string) {
	switch n := utf8.RuneCountInString(s); {
	case n == 0:
		v.Add("vehicle_type", "required")
	case n > maxType:
		v.Add("vehicle_type", "too long")
	}
}

func checkSeats(v *apperr.Collector, n int) {
	if n < 1 || n > maxSeats {
		v.Add("seats", "must be between 1 and 100")
	}
}
