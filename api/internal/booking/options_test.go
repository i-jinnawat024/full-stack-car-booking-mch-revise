package booking

import (
	"reflect"
	"testing"
)

func TestVehicleReasons(t *testing.T) {
	b := bookingFor(userA, StatusApproved)
	b.Passengers = []string{"a", "b", "c"}
	ok := CandidateVehicle{Seats: 3, Available: true}
	for _, tc := range []struct {
		name string
		v    CandidateVehicle
		want []Reason
	}{
		{"free", ok, []Reason{}},
		{"exactly enough seats", CandidateVehicle{Seats: 3, Available: true}, []Reason{}},
		{"one seat short", CandidateVehicle{Seats: 2, Available: true}, []Reason{ReasonSeatsTooFew}},
		{"unavailable", CandidateVehicle{Seats: 3}, []Reason{ReasonUnavailable}},
		{"busy", CandidateVehicle{Seats: 3, Available: true, Busy: true}, []Reason{ReasonTimeConflict}},
		{"everything wrong, in a stable order", CandidateVehicle{Seats: 1, Busy: true}, []Reason{ReasonUnavailable, ReasonSeatsTooFew, ReasonTimeConflict}},
	} {
		got := VehicleReasons(b, tc.v)
		if got == nil || !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: %#v, want %#v", tc.name, got, tc.want)
		}
	}
	b.Passengers = nil
	if got := VehicleReasons(b, CandidateVehicle{Seats: 1, Available: true}); len(got) != 0 {
		t.Errorf("no passengers: %v", got)
	}
}

// The options and Assign must agree: whatever a selectable option is, Assign's
// own checks accept it (seats/availability) and vice versa.
func TestOptionsAgreeWithAssign(t *testing.T) {
	for passengers := 0; passengers <= 4; passengers++ {
		for seats := 1; seats <= 4; seats++ {
			for _, avail := range []bool{true, false} {
				b := bookingFor(userA, StatusApproved)
				b.Passengers = make([]string, passengers)
				v := CandidateVehicle{Seats: seats, Available: avail}
				optionsSay := len(VehicleReasons(b, v)) == 0
				assignSays := avail && passengers <= seats
				if optionsSay != assignSays {
					t.Errorf("passengers=%d seats=%d available=%v: options %v, assign %v", passengers, seats, avail, optionsSay, assignSays)
				}
			}
		}
	}
}

func TestAssignmentOptions(t *testing.T) {
	q, r := newQueries()
	b := bookingFor(userA, StatusApproved)
	b.Passengers = []string{"a", "b", "c"}
	r.bookings[b.ID] = b
	r.cands = Candidates{
		Vehicles: []CandidateVehicle{
			{ID: "v1", Plate: "1", Seats: 4, Available: true},
			{ID: "v2", Plate: "2", Seats: 2, Available: true},
			{ID: "v3", Plate: "3", Seats: 9, Available: true, Busy: true},
		},
		Drivers: []CandidateDriver{{ID: "d1", Name: "ก"}, {ID: "d2", Name: "ข", Busy: true}},
	}
	o, err := q.AssignmentOptions(ctx, admin, b.ID)
	wantNoErr(t, "admin", err)
	var sel []bool
	for _, v := range o.Vehicles {
		sel = append(sel, v.Selectable())
	}
	if !reflect.DeepEqual(sel, []bool{true, false, false}) || o.Vehicles[1].Reasons[0] != ReasonSeatsTooFew || o.Vehicles[2].Reasons[0] != ReasonTimeConflict {
		t.Errorf("vehicles: %+v", o.Vehicles)
	}
	if len(o.Drivers) != 2 || !o.Drivers[0].Selectable() || o.Drivers[1].Selectable() || o.Drivers[1].Reasons[0] != ReasonTimeConflict || o.Drivers[0].Reasons == nil {
		t.Errorf("drivers: %+v", o.Drivers)
	}
	if o.Vehicles[0].ID != "v1" || o.Drivers[0].Name != "ก" {
		t.Error("order or identity lost")
	}

	// reassignment: an assigned booking is allowed too
	a := bookingFor(userA, StatusAssigned)
	a.ID = "b-assigned"
	r.bookings[a.ID] = a
	if _, err := q.AssignmentOptions(ctx, admin, a.ID); err != nil {
		t.Errorf("assigned booking: %v", err)
	}

	// nobody but an admin, and nothing for a booking that cannot be assigned
	_, err = q.AssignmentOptions(ctx, userA, b.ID)
	wantErr(t, "owner", err, ErrForbidden)
	_, err = q.AssignmentOptions(ctx, approver1, b.ID)
	wantErr(t, "approver", err, ErrForbidden)
	_, err = q.AssignmentOptions(ctx, driver1, b.ID)
	wantErr(t, "driver (cannot see it)", err, ErrNotFound)
	_, err = q.AssignmentOptions(ctx, userB, b.ID)
	wantErr(t, "stranger", err, ErrNotFound)
	_, err = q.AssignmentOptions(ctx, admin, "missing")
	wantErr(t, "missing", err, ErrNotFound)
	for _, st := range []Status{StatusPendingApproval, StatusFleetRejected, StatusRejected, StatusCompleted, StatusCancelled} {
		x := bookingFor(userA, st)
		x.ID = "x-" + string(st)
		r.bookings[x.ID] = x
		_, err := q.AssignmentOptions(ctx, admin, x.ID)
		wantErr(t, "status "+string(st), err, ErrIllegalTransition)
	}
}
