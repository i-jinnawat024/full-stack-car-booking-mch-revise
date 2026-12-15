package booking

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"carbooking/internal/auth"
)

// Monday 14 Dec 2026, 10:00 Bangkok.
var testNow = time.Date(2026, 12, 14, 10, 0, 0, 0, Bangkok)

var (
	userA     = auth.Principal{UserID: "u1", Name: "สมชาย", OrgID: "org1", Role: auth.RoleUser}
	userB     = auth.Principal{UserID: "u2", Name: "สมหญิง", OrgID: "org1", Role: auth.RoleUser}
	approver1 = auth.Principal{UserID: "a1", Name: "หัวหน้า หนึ่ง", OrgID: "org1", Role: auth.RoleApprover}
	approver3 = auth.Principal{UserID: "a3", Name: "หัวหน้า สาม", OrgID: "org1", Role: auth.RoleApprover}
	approver2 = auth.Principal{UserID: "a2", Name: "หัวหน้า สอง", OrgID: "org2", Role: auth.RoleApprover}
	admin     = auth.Principal{UserID: "adm", Name: "ผู้จัดรถ", OrgID: "org9", Role: auth.RoleAdmin}
	driver1   = auth.Principal{UserID: "d1", Name: "คนขับ หนึ่ง", OrgID: "org9", Role: auth.RoleDriver}
)

func at(day, hour int) time.Time { return time.Date(2026, 12, day, hour, 0, 0, 0, Bangkok) }

// validDetails: starts Wednesday 16 Dec 09:00 (2 working days after testNow).
func validDetails() Details {
	return Details{
		Purpose: "ประชุมที่สำนักงานใหญ่", Origin: "สำนักงาน", Destination: "กรุงเทพ",
		StartAt: at(16, 9), EndAt: at(16, 17),
		Passengers: []string{"สมชาย", "สมศรี"},
	}
}

type fixedClock struct{ t time.Time }

func (c *fixedClock) Now() time.Time { return c.t }

// fakeDir is an in-memory Directory.
type fakeDir struct {
	requesters map[string]Requester
	vehicles   map[string]Vehicle
	drivers    map[string]Driver
	lead       int

	conflicts    []Conflict // returned by Conflicts
	conflictsErr error
	conflictArgs []string
}

func (d *fakeDir) Requester(_ context.Context, id string) (Requester, error) {
	r, ok := d.requesters[id]
	if !ok {
		return Requester{}, ErrNotFound
	}
	return r, nil
}
func (d *fakeDir) Vehicle(_ context.Context, id string) (Vehicle, error) {
	v, ok := d.vehicles[id]
	if !ok {
		return Vehicle{}, ErrNotFound
	}
	return v, nil
}
func (d *fakeDir) Driver(_ context.Context, id string) (Driver, error) {
	v, ok := d.drivers[id]
	if !ok {
		return Driver{}, ErrNotFound
	}
	return v, nil
}
func (d *fakeDir) MinLeadWorkingDays(context.Context) (int, error) { return d.lead, nil }
func (d *fakeDir) Conflicts(_ context.Context, bookingID, vehicleID, driverID string) ([]Conflict, error) {
	d.conflictArgs = []string{bookingID, vehicleID, driverID}
	return d.conflicts, d.conflictsErr
}

// fakeStore is an in-memory Store with the two behaviours the use cases rely
// on from the real one: version-guarded Update, and rollback when fn fails.
type fakeStore struct {
	rows      map[string]Booking
	events    []Event
	seq       int
	updateErr error // injected, e.g. ErrResourceConflict
}

func (s *fakeStore) InTx(_ context.Context, fn func(Tx) error) error {
	rows := make(map[string]Booking, len(s.rows))
	for k, v := range s.rows {
		rows[k] = v
	}
	nEvents, seq := len(s.events), s.seq
	if err := fn(&fakeTx{s}); err != nil {
		s.rows, s.events, s.seq = rows, s.events[:nEvents], seq // rollback
		return err
	}
	return nil
}

type fakeTx struct{ s *fakeStore }

func (t *fakeTx) Get(_ context.Context, id string) (Booking, error) {
	b, ok := t.s.rows[id]
	if !ok {
		return Booking{}, ErrNotFound
	}
	return b, nil
}
func (t *fakeTx) Insert(_ context.Context, b Booking) (Booking, error) {
	t.s.seq++
	b.ID = fmt.Sprintf("b%d", t.s.seq)
	b.No = fmt.Sprintf("2026-%d", t.s.seq)
	b.Version = 1
	t.s.rows[b.ID] = b
	return b, nil
}
func (t *fakeTx) Update(_ context.Context, b Booking, expected int) (Booking, error) {
	if t.s.updateErr != nil {
		return Booking{}, t.s.updateErr
	}
	cur := t.s.rows[b.ID]
	if cur.Version != expected {
		return Booking{}, ErrVersionConflict
	}
	b.Version = expected + 1
	t.s.rows[b.ID] = b
	return b, nil
}
func (t *fakeTx) AddEvent(_ context.Context, e Event) error {
	t.s.events = append(t.s.events, e)
	return nil
}

type env struct {
	t     *testing.T
	svc   *Service
	store *fakeStore
	dir   *fakeDir
	clock *fixedClock
}

func newEnv(t *testing.T) *env {
	t.Helper()
	dir := &fakeDir{
		requesters: map[string]Requester{},
		vehicles: map[string]Vehicle{
			"v1": {ID: "v1", Plate: "1กก 1234", Seats: 4, Available: true, LastOdometer: 1_000_00},
			"v2": {ID: "v2", Plate: "2ขข 5678", Seats: 9, Available: true, LastOdometer: 2_000_00},
			"v3": {ID: "v3", Plate: "3คค 9999", Seats: 1, Available: true},
			"v4": {ID: "v4", Plate: "4งง 0000", Seats: 4, Available: false},
		},
		drivers: map[string]Driver{"d1": {ID: "d1", Name: "คนขับ หนึ่ง"}},
		lead:    1,
	}
	for _, p := range []auth.Principal{userA, userB, approver1, approver2, approver3, admin, driver1} {
		dir.requesters[p.UserID] = Requester{
			ID: p.UserID, Name: p.Name, OrgID: p.OrgID, OrgName: "หน่วยงาน " + p.OrgID,
			Mobile: "0812345678", Role: p.Role,
		}
	}
	clock := &fixedClock{t: testNow}
	store := &fakeStore{rows: map[string]Booking{}}
	return &env{t: t, svc: NewService(store, dir, clock), store: store, dir: dir, clock: clock}
}

func (e *env) create(p auth.Principal) Booking {
	e.t.Helper()
	b, err := e.svc.Create(context.Background(), p, CreateInput{Details: validDetails()})
	if err != nil {
		e.t.Fatalf("create: %v", err)
	}
	return b
}

func (e *env) approved(requester, by auth.Principal) Booking {
	e.t.Helper()
	b := e.create(requester)
	b, err := e.svc.Approve(context.Background(), by, b.ID, b.Version, "")
	if err != nil {
		e.t.Fatalf("approve: %v", err)
	}
	return b
}

func (e *env) assigned(vehicle string) Booking {
	e.t.Helper()
	b := e.approved(userA, approver1)
	b, err := e.svc.Assign(context.Background(), admin, b.ID, AssignInput{Version: b.Version, VehicleID: vehicle, DriverID: "d1"})
	if err != nil {
		e.t.Fatalf("assign: %v", err)
	}
	return b
}

func (e *env) get(id string) Booking { return e.store.rows[id] }

func (e *env) eventTypes() []EventType {
	var out []EventType
	for _, ev := range e.store.events {
		out = append(out, ev.Type)
	}
	return out
}

func wantErr(t *testing.T, label string, got, want error) {
	t.Helper()
	if !errors.Is(got, want) {
		t.Errorf("%s: got error %v, want %v", label, got, want)
	}
}

func wantNoErr(t *testing.T, label string, err error) {
	t.Helper()
	if err != nil {
		t.Fatalf("%s: unexpected error: %v", label, err)
	}
}
