package fleet

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"carbooking/internal/auth"
	"carbooking/internal/booking"
	"carbooking/internal/platform/apperr"
)

var ctx = context.Background()

const vid = "11111111-2222-3333-4444-555555555555"

var (
	admin = auth.Principal{UserID: "a", Role: auth.RoleAdmin}
	roles = []auth.Principal{
		{Role: auth.RoleUser}, {Role: auth.RoleApprover}, {Role: auth.RoleDriver}, {Role: "hacker"}, {},
	}
)

type fakeStore struct {
	calls []string
	ret   Vehicle
	list  []Vehicle
	err   error

	gotFilter Filter
	gotNew    NewVehicle
	gotID     string
	gotChange Changes
}

func (s *fakeStore) List(_ context.Context, f Filter) ([]Vehicle, error) {
	s.calls, s.gotFilter = append(s.calls, "List"), f
	return s.list, s.err
}
func (s *fakeStore) Get(_ context.Context, id string) (Vehicle, error) {
	s.calls, s.gotID = append(s.calls, "Get"), id
	return s.ret, s.err
}
func (s *fakeStore) Create(_ context.Context, v NewVehicle) (Vehicle, error) {
	s.calls, s.gotNew = append(s.calls, "Create"), v
	return s.ret, s.err
}
func (s *fakeStore) Update(_ context.Context, id string, c Changes) (Vehicle, error) {
	s.calls, s.gotID, s.gotChange = append(s.calls, "Update"), id, c
	return s.ret, s.err
}
func (s *fakeStore) Delete(_ context.Context, id string) error {
	s.calls, s.gotID = append(s.calls, "Delete"), id
	return s.err
}

func fields(t *testing.T, err error) []string {
	t.Helper()
	var ve *apperr.ValidationError
	if !errors.As(err, &ve) {
		t.Fatalf("want a validation error, got %v", err)
	}
	var out []string
	for _, f := range ve.Fields {
		out = append(out, f.Field)
	}
	return out
}

func str(s string) *string { return &s }
func num(n int) *int       { return &n }

func TestOnlyAdminsMayUseFleet(t *testing.T) {
	for _, p := range roles {
		st := &fakeStore{}
		svc := NewService(st)
		_, e1 := svc.List(ctx, p, Filter{})
		_, e2 := svc.Get(ctx, p, vid)
		_, e3 := svc.Create(ctx, p, NewVehicle{Plate: "1กข", Type: "รถตู้", Seats: 4})
		_, e4 := svc.Update(ctx, p, vid, Changes{Seats: num(5)})
		e5 := svc.Delete(ctx, p, vid)
		for i, err := range []error{e1, e2, e3, e4, e5} {
			if !errors.Is(err, auth.ErrForbidden) {
				t.Errorf("role %q, call %d: %v", p.Role, i, err)
			}
		}
		if len(st.calls) != 0 {
			t.Errorf("role %q reached the store: %v", p.Role, st.calls)
		}
	}
}

func TestMalformedIDIsNotFoundWithoutTouchingTheStore(t *testing.T) {
	st := &fakeStore{}
	svc := NewService(st)
	for _, id := range []string{"", "nope", "1", vid + "0", "' OR 1=1 --"} {
		_, e1 := svc.Get(ctx, admin, id)
		_, e2 := svc.Update(ctx, admin, id, Changes{Seats: num(5)})
		e3 := svc.Delete(ctx, admin, id)
		for i, err := range []error{e1, e2, e3} {
			if !errors.Is(err, ErrNotFound) {
				t.Errorf("id %q call %d: %v", id, i, err)
			}
		}
	}
	if len(st.calls) != 0 {
		t.Errorf("store called: %v", st.calls)
	}
}

func TestCreate(t *testing.T) {
	st := &fakeStore{ret: Vehicle{ID: vid}}
	svc := NewService(st)
	v, err := svc.Create(ctx, admin, NewVehicle{Plate: "  1กก 1234 ", Type: " รถตู้ ", Seats: 9, LastOdometer: 123_45})
	if err != nil || v.ID != vid {
		t.Fatal(v, err)
	}
	want := NewVehicle{Plate: "1กก 1234", Type: "รถตู้", Seats: 9, Status: StatusAvailable, LastOdometer: 123_45}
	if st.gotNew != want {
		t.Errorf("stored %+v, want %+v (trimmed, default status available)", st.gotNew, want)
	}
	if _, err := svc.Create(ctx, admin, NewVehicle{Plate: "x", Type: "y", Seats: 1, Status: StatusUnavailable}); err != nil || st.gotNew.Status != StatusUnavailable {
		t.Errorf("explicit status lost: %+v %v", st.gotNew, err)
	}

	for _, tc := range []struct {
		name string
		in   NewVehicle
		want []string
	}{
		{"empty", NewVehicle{}, []string{"plate", "vehicle_type", "seats"}},
		{"blank after trim", NewVehicle{Plate: "   ", Type: "\t", Seats: 4}, []string{"plate", "vehicle_type"}},
		{"plate 21 characters", NewVehicle{Plate: strings.Repeat("ก", 21), Type: "t", Seats: 4}, []string{"plate"}},
		{"type 101 characters", NewVehicle{Plate: "p", Type: strings.Repeat("ก", 101), Seats: 4}, []string{"vehicle_type"}},
		{"zero seats", NewVehicle{Plate: "p", Type: "t", Seats: 0}, []string{"seats"}},
		{"101 seats", NewVehicle{Plate: "p", Type: "t", Seats: 101}, []string{"seats"}},
		{"bad status", NewVehicle{Plate: "p", Type: "t", Seats: 4, Status: "broken"}, []string{"status"}},
		{"negative odometer", NewVehicle{Plate: "p", Type: "t", Seats: 4, LastOdometer: -1}, []string{"last_odometer"}},
		{"odometer above numeric(10,2)", NewVehicle{Plate: "p", Type: "t", Seats: 4, LastOdometer: maxOdoHund + 1}, []string{"last_odometer"}},
	} {
		before := len(st.calls)
		_, err := svc.Create(ctx, admin, tc.in)
		if got := fields(t, err); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: fields %v, want %v", tc.name, got, tc.want)
		}
		if len(st.calls) != before {
			t.Errorf("%s: invalid input reached the store", tc.name)
		}
	}
	// the boundaries themselves are fine (20 / 100 characters are counted as characters, not bytes)
	ok := NewVehicle{Plate: strings.Repeat("ก", 20), Type: strings.Repeat("ก", 100), Seats: 100, LastOdometer: maxOdoHund}
	if _, err := svc.Create(ctx, admin, ok); err != nil {
		t.Errorf("boundary values refused: %v", err)
	}

	st.err = &apperr.DuplicateError{Field: "plate"}
	_, err = svc.Create(ctx, admin, ok)
	if !errors.Is(err, apperr.ErrDuplicate) {
		t.Errorf("duplicate lost: %v", err)
	}
}

func TestUpdate(t *testing.T) {
	st := &fakeStore{ret: Vehicle{ID: vid}}
	svc := NewService(st)
	unavailable := StatusUnavailable
	_, err := svc.Update(ctx, admin, vid, Changes{Plate: str(" 9กก 9 "), Type: str("  รถเก๋ง"), Seats: num(5), Status: &unavailable})
	if err != nil {
		t.Fatal(err)
	}
	c := st.gotChange
	if st.gotID != vid || *c.Plate != "9กก 9" || *c.Type != "รถเก๋ง" || *c.Seats != 5 || *c.Status != StatusUnavailable {
		t.Errorf("update: %s %+v", st.gotID, c)
	}
	// only what was given is sent
	_, _ = svc.Update(ctx, admin, vid, Changes{Seats: num(7)})
	if c := st.gotChange; c.Plate != nil || c.Type != nil || c.Status != nil || *c.Seats != 7 {
		t.Errorf("absent fields were set: %+v", c)
	}

	n := len(st.calls)
	_, err = svc.Update(ctx, admin, vid, Changes{})
	if got := fields(t, err); !reflect.DeepEqual(got, []string{"changes"}) {
		t.Errorf("empty changes: %v", got)
	}
	bad := Status("x")
	_, err = svc.Update(ctx, admin, vid, Changes{Plate: str("  "), Type: str(""), Seats: num(0), Status: &bad})
	if got := fields(t, err); !reflect.DeepEqual(got, []string{"plate", "vehicle_type", "seats", "status"}) {
		t.Errorf("fields: %v", got)
	}
	_, err = svc.Update(ctx, admin, vid, Changes{Seats: num(101)})
	fields(t, err)
	if len(st.calls) != n {
		t.Error("invalid updates reached the store")
	}

	st.err = ErrNotFound
	_, err = svc.Update(ctx, admin, vid, Changes{Seats: num(2)})
	if !errors.Is(err, ErrNotFound) {
		t.Errorf("store error lost: %v", err)
	}
}

func TestListAndDelete(t *testing.T) {
	st := &fakeStore{list: []Vehicle{{ID: "x"}}}
	svc := NewService(st)
	out, err := svc.List(ctx, admin, Filter{Search: "  กก  ", Status: StatusAvailable})
	if err != nil || len(out) != 1 || st.gotFilter != (Filter{Search: "กก", Status: StatusAvailable}) {
		t.Errorf("list: %v %v %+v", out, err, st.gotFilter)
	}
	_, err = svc.List(ctx, admin, Filter{Search: strings.Repeat("ก", 101), Status: "x"})
	if got := fields(t, err); !reflect.DeepEqual(got, []string{"q", "status"}) {
		t.Errorf("fields: %v", got)
	}
	if _, err := svc.List(ctx, admin, Filter{Search: strings.Repeat("ก", 100)}); err != nil {
		t.Errorf("a 100-character search was refused: %v", err)
	}

	if err := svc.Delete(ctx, admin, vid); err != nil || st.gotID != vid {
		t.Errorf("delete: %v %s", err, st.gotID)
	}
	st.err = apperr.ErrInUse
	if err := svc.Delete(ctx, admin, vid); !errors.Is(err, apperr.ErrInUse) {
		t.Errorf("in-use lost: %v", err)
	}
}

var _ = booking.Odometer(0)
