package booking

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"carbooking/internal/auth"
)

var ctx = context.Background()

func TestLifecycle(t *testing.T) {
	e := newEnv(t)

	b := e.create(userA)
	if b.Status != StatusPendingApproval || b.Version != 1 || b.No == "" {
		t.Fatalf("after create: %+v", b)
	}
	if b.Requester.Name != userA.Name || b.Requester.OrgName == "" || b.Requester.Mobile != "0812345678" {
		t.Errorf("requester snapshot not taken: %+v", b.Requester)
	}

	b, err := e.svc.Approve(ctx, approver1, b.ID, b.Version, "ok")
	wantNoErr(t, "approve", err)
	if b.Status != StatusApproved || b.ApproverID != "a1" || b.ApproverName != approver1.Name || !b.ApprovedAt.Equal(testNow) {
		t.Errorf("after approve: %+v", b)
	}

	b, err = e.svc.Assign(ctx, admin, b.ID, AssignInput{Version: b.Version, VehicleID: "v1", DriverID: "d1"})
	wantNoErr(t, "assign", err)
	if b.Status != StatusAssigned || b.Assignment == nil || b.Assignment.VehiclePlate != "1กก 1234" ||
		b.Assignment.DriverName != "คนขับ หนึ่ง" || b.Assignment.FleetAdminName != admin.Name {
		t.Errorf("after assign: %+v", b.Assignment)
	}

	b, err = e.svc.Complete(ctx, admin, b.ID, CompleteInput{Version: b.Version, KMStart: 1_000_00, KMEnd: 1_125_50})
	wantNoErr(t, "complete", err)
	if b.Status != StatusCompleted || b.Completion.TotalKM() != 125_50 || b.Completion.KMStartExpected != 1_000_00 {
		t.Errorf("after complete: %+v", b.Completion)
	}

	if b.Version != 4 {
		t.Errorf("version = %d, want 4 (one bump per command)", b.Version)
	}
	wantEvents := []EventType{EventSubmitted, EventApproved, EventAssigned, EventCompleted}
	if got := e.eventTypes(); !reflect.DeepEqual(got, wantEvents) {
		t.Errorf("events = %v, want %v", got, wantEvents)
	}
	last := e.store.events[1]
	if last.From != StatusPendingApproval || last.To != StatusApproved || last.ActorName != approver1.Name || last.Note != "ok" {
		t.Errorf("approve event = %+v", last)
	}
}

func TestCreateRules(t *testing.T) {
	e := newEnv(t)
	create := func(mut func(*CreateInput)) error {
		in := CreateInput{Details: validDetails()}
		mut(&in)
		_, err := e.svc.Create(ctx, userA, in)
		return err
	}

	wantErr(t, "same-day booking with lead 1", create(func(in *CreateInput) {
		in.StartAt, in.EndAt = at(14, 15), at(14, 17)
	}), ErrBookingTooSoon)
	wantErr(t, "start in the past", create(func(in *CreateInput) {
		in.StartAt, in.EndAt = at(14, 8), at(14, 9)
	}), ErrStartInPast)
	if !fieldsOf(create(func(in *CreateInput) { in.Passengers = nil }))["passengers"] {
		t.Error("expected validation error on passengers")
	}
	if !fieldsOf(create(func(in *CreateInput) { in.ContactMobile = "12345" }))["contact_mobile"] {
		t.Error("expected validation error on contact_mobile")
	}
	if n := len(e.store.rows); n != 0 {
		t.Errorf("%d rows stored by failed creates", n)
	}

	e.dir.lead = 0
	wantNoErr(t, "same day allowed once lead is 0", create(func(in *CreateInput) {
		in.StartAt, in.EndAt = at(14, 15), at(14, 17)
	}))

	b, err := e.svc.Create(ctx, userA, CreateInput{Details: validDetails(), ContactMobile: "0899999999"})
	wantNoErr(t, "contact mobile", err)
	if b.Requester.Mobile != "0899999999" {
		t.Errorf("mobile override not applied: %q", b.Requester.Mobile)
	}
}

func TestApprovalAuthorization(t *testing.T) {
	tests := []struct {
		name      string
		requester auth.Principal
		by        auth.Principal
		want      error
	}{
		{"approver of same org", userA, approver1, nil},
		{"approver of another org cannot even see it", userA, approver2, ErrNotFound},
		{"colleague cannot see it", userA, userB, ErrNotFound},
		{"admin is not the approver of a normal booking", userA, admin, ErrForbidden},
		{"requester themself (plain user)", userA, userA, ErrForbidden},
		{"approver approving their own booking", approver1, approver1, ErrSelfApproval},
		{"peer approver of same org approves an approver's booking", approver1, approver3, nil},
		{"approver of another org approves an approver's booking", approver1, approver2, nil},
		{"admin approves an approver's booking", approver1, admin, nil},
		{"admin approving their own booking", admin, admin, ErrSelfApproval},
	}
	for _, tc := range tests {
		e := newEnv(t)
		b := e.create(tc.requester)
		got, err := e.svc.Approve(ctx, tc.by, b.ID, b.Version, "")
		wantErr(t, tc.name, err, tc.want)
		if tc.want != nil && e.get(b.ID).Status != StatusPendingApproval {
			t.Errorf("%s: status changed despite error", tc.name)
		}
		if tc.want == nil && (got.Status != StatusApproved || got.ApproverID != tc.by.UserID) {
			t.Errorf("%s: %+v", tc.name, got)
		}
	}
}

func TestVersionConflict(t *testing.T) {
	e := newEnv(t)
	b := e.create(userA)
	_, err := e.svc.Approve(ctx, approver1, b.ID, b.Version+1, "")
	wantErr(t, "stale/wrong version", err, ErrVersionConflict)

	// two approvers act on the same version: the second one loses
	_, err = e.svc.Approve(ctx, approver1, b.ID, b.Version, "")
	wantNoErr(t, "first approver", err)
	_, err = e.svc.Reject(ctx, approver3, b.ID, b.Version, "too late")
	wantErr(t, "second approver with the old version", err, ErrVersionConflict)
	if e.get(b.ID).Status != StatusApproved {
		t.Error("loser must not change the booking")
	}

	// the version is checked before the status, so a stale client is told to reload
	// instead of being told "illegal transition" about a state it has not seen yet
	_, err = e.svc.Approve(ctx, approver1, b.ID, b.Version, "")
	wantErr(t, "stale version on a booking that has moved on", err, ErrVersionConflict)
}

// run() re-checks every status change against the state machine, so a faulty
// use case cannot skip a rule. No real use case does this; simulate one.
func TestRunRefusesIllegalTransitionFromMutate(t *testing.T) {
	e := newEnv(t)
	b := e.create(userA)
	_, err := e.svc.run(ctx, approver1, b.ID, b.Version, ActionApprove,
		func(b *Booking, _ time.Time) (EventType, string, error) {
			b.Status = StatusCompleted // pending_approval -> completed is not allowed
			return EventCompleted, "", nil
		})
	if err == nil {
		t.Fatal("expected an error")
	}
	if got := e.get(b.ID); got.Status != StatusPendingApproval || got.Version != b.Version {
		t.Errorf("booking changed: %+v", got)
	}
}

func TestIllegalTransitions(t *testing.T) {
	e := newEnv(t)
	b := e.approved(userA, approver1)

	_, err := e.svc.Approve(ctx, approver1, b.ID, b.Version, "")
	wantErr(t, "approve twice", err, ErrIllegalTransition)

	_, err = e.svc.Complete(ctx, admin, b.ID, CompleteInput{Version: b.Version, KMStart: 1, KMEnd: 2})
	wantErr(t, "complete before assignment", err, ErrIllegalTransition)

	// a rejected booking is final: rejected -> approved is not allowed
	p := e.create(userA)
	p, err = e.svc.Reject(ctx, approver1, p.ID, p.Version, "no budget")
	wantNoErr(t, "reject", err)
	_, err = e.svc.Approve(ctx, approver1, p.ID, p.Version, "")
	wantErr(t, "approve after reject", err, ErrIllegalTransition)
}

func TestRejectAndWithdraw(t *testing.T) {
	e := newEnv(t)
	b := e.create(userA)
	_, err := e.svc.Reject(ctx, approver1, b.ID, b.Version, "  ")
	if !fieldsOf(err)["note"] {
		t.Errorf("reject without note: %v", err)
	}

	b = e.approved(userA, approver1)
	b, err = e.svc.Reject(ctx, approver1, b.ID, b.Version, "plans changed") // withdraw
	wantNoErr(t, "withdraw approval", err)
	if b.Status != StatusRejected || b.ApproverID != "" {
		t.Errorf("after withdraw: %+v", b)
	}

	a := e.assigned("v1")
	_, err = e.svc.Reject(ctx, approver1, a.ID, a.Version, "too late")
	wantErr(t, "withdraw after assignment", err, ErrIllegalTransition)
}

func TestFleetRejectThenResubmit(t *testing.T) {
	e := newEnv(t)
	b := e.approved(userA, approver1)

	_, err := e.svc.FleetReject(ctx, admin, b.ID, b.Version, "")
	if !fieldsOf(err)["note"] {
		t.Errorf("fleet reject without note: %v", err)
	}
	_, err = e.svc.FleetReject(ctx, approver1, b.ID, b.Version, "no car")
	wantErr(t, "non-admin fleet reject", err, ErrForbidden)

	b, err = e.svc.FleetReject(ctx, admin, b.ID, b.Version, "no car free that day")
	wantNoErr(t, "fleet reject", err)
	if b.Status != StatusFleetRejected {
		t.Fatalf("status = %s", b.Status)
	}

	_, err = e.svc.Resubmit(ctx, userB, b.ID, b.Version, nil)
	wantErr(t, "resubmit by someone else", err, ErrNotFound)

	// too-soon start on resubmit is refused and nothing changes
	soon := at(14, 15)
	_, err = e.svc.Resubmit(ctx, userA, b.ID, b.Version, &Changes{StartAt: &soon})
	wantErr(t, "resubmit too soon", err, ErrBookingTooSoon)
	if got := e.get(b.ID); got.Status != StatusFleetRejected || got.Version != b.Version {
		t.Errorf("failed resubmit changed the booking: %+v", got)
	}

	newStart, newEnd := at(17, 9), at(17, 12)
	b, err = e.svc.Resubmit(ctx, userA, b.ID, b.Version, &Changes{StartAt: &newStart, EndAt: &newEnd})
	wantNoErr(t, "resubmit", err)
	if b.Status != StatusPendingApproval || b.ApproverID != "" || !b.StartAt.Equal(newStart) {
		t.Errorf("after resubmit: %+v", b)
	}

	// back in the approver's queue; the loop can run again
	b, err = e.svc.Approve(ctx, approver1, b.ID, b.Version, "")
	wantNoErr(t, "approve again", err)
	want := []EventType{EventSubmitted, EventApproved, EventFleetRejected, EventResubmitted, EventApproved}
	if got := e.eventTypes(); !reflect.DeepEqual(got, want) {
		t.Errorf("events = %v, want %v", got, want)
	}
	if e.store.events[2].Note != "no car free that day" {
		t.Errorf("fleet reject note lost: %+v", e.store.events[2])
	}
}

func TestAssign(t *testing.T) {
	e := newEnv(t)
	b := e.approved(userA, approver1) // 2 passengers

	assign := func(who auth.Principal, vehicle, drv string) error {
		_, err := e.svc.Assign(ctx, who, b.ID, AssignInput{Version: b.Version, VehicleID: vehicle, DriverID: drv})
		return err
	}
	wantErr(t, "not an admin", assign(approver1, "v1", "d1"), ErrForbidden)
	wantErr(t, "2 passengers, 1 seat", assign(admin, "v3", "d1"), ErrSeatsExceeded)
	wantErr(t, "unavailable vehicle", assign(admin, "v4", "d1"), ErrVehicleUnavailable)
	if !fieldsOf(assign(admin, "nope", "d1"))["vehicle_id"] {
		t.Error("unknown vehicle should be a validation error on vehicle_id")
	}
	if !fieldsOf(assign(admin, "v1", "nope"))["driver_id"] {
		t.Error("unknown driver should be a validation error on driver_id")
	}
	if got := e.get(b.ID); got.Status != StatusApproved || got.Assignment != nil {
		t.Fatalf("failed assigns changed the booking: %+v", got)
	}

	// 2 passengers fit in v1 (4 seats)
	wantNoErr(t, "assign v1", assign(admin, "v1", "d1"))

	// reassign: same status, new vehicle, event says "reassigned"
	cur := e.get(b.ID)
	cur, err := e.svc.Assign(ctx, admin, cur.ID, AssignInput{Version: cur.Version, VehicleID: "v2", DriverID: "d1"})
	wantNoErr(t, "reassign", err)
	if cur.Status != StatusAssigned || cur.Assignment.VehicleID != "v2" {
		t.Errorf("after reassign: %+v", cur.Assignment)
	}
	if got := e.eventTypes(); got[len(got)-1] != EventReassigned {
		t.Errorf("events = %v", got)
	}
}

func TestAssignPropagatesResourceConflict(t *testing.T) {
	e := newEnv(t)
	b := e.approved(userA, approver1)
	e.store.updateErr = ErrResourceConflict // what the real store returns for SQLSTATE 23P01
	before := len(e.store.events)

	_, err := e.svc.Assign(ctx, admin, b.ID, AssignInput{Version: b.Version, VehicleID: "v1", DriverID: "d1"})
	wantErr(t, "overlap", err, ErrResourceConflict)
	if len(e.store.events) != before {
		t.Error("no audit event may be written for a failed command")
	}
}

func TestAssignConflictCarriesWhoIsInTheWay(t *testing.T) {
	e := newEnv(t)
	b := e.approved(userA, approver1)
	e.store.updateErr = ErrResourceConflict
	other := Conflict{Resource: "vehicle", BookingID: "x", BookingNo: "2026-9", StartAt: testNow, EndAt: testNow.Add(time.Hour)}
	e.dir.conflicts = []Conflict{other}

	_, err := e.svc.Assign(ctx, admin, b.ID, AssignInput{Version: b.Version, VehicleID: "v1", DriverID: "d1"})
	wantErr(t, "still an ErrResourceConflict", err, ErrResourceConflict)
	var rc *ResourceConflictError
	if !errors.As(err, &rc) || len(rc.Conflicts) != 1 || rc.Conflicts[0] != other {
		t.Fatalf("conflicts: %#v", err)
	}
	if !reflect.DeepEqual(e.dir.conflictArgs, []string{b.ID, "v1", "d1"}) {
		t.Errorf("lookup args: %v", e.dir.conflictArgs)
	}

	// the explanation is a bonus: if the lookup fails or finds nothing the plain error stands
	e.dir.conflictsErr = errors.New("db down")
	_, err = e.svc.Assign(ctx, admin, b.ID, AssignInput{Version: b.Version, VehicleID: "v1", DriverID: "d1"})
	if !errors.Is(err, ErrResourceConflict) || errors.As(err, &rc) {
		t.Errorf("lookup failure: %v", err)
	}
	e.dir.conflictsErr, e.dir.conflicts = nil, nil
	_, err = e.svc.Assign(ctx, admin, b.ID, AssignInput{Version: b.Version, VehicleID: "v1", DriverID: "d1"})
	if !errors.Is(err, ErrResourceConflict) || errors.As(err, &rc) {
		t.Errorf("no rows found: %v", err)
	}

	// other failures never trigger the lookup
	e.dir.conflictArgs, e.store.updateErr = nil, nil
	_, err = e.svc.Assign(ctx, userA, b.ID, AssignInput{Version: b.Version, VehicleID: "v1", DriverID: "d1"})
	wantErr(t, "forbidden", err, ErrForbidden)
	if e.dir.conflictArgs != nil {
		t.Error("conflict lookup ran for an unrelated error")
	}
}

func TestCancel(t *testing.T) {
	t.Run("assigned booking releases its resources", func(t *testing.T) {
		e := newEnv(t)
		b := e.assigned("v1")
		b, err := e.svc.Cancel(ctx, userA, b.ID, b.Version, "trip dropped")
		wantNoErr(t, "cancel", err)
		if b.Status != StatusCancelled || b.Assignment != nil {
			t.Errorf("after cancel: %+v", b)
		}
	})
	t.Run("every live status can be cancelled by the owner", func(t *testing.T) {
		e := newEnv(t)
		p := e.create(userA)
		a := e.approved(userA, approver1)
		f := e.approved(userA, approver1)
		f, _ = e.svc.FleetReject(ctx, admin, f.ID, f.Version, "x")
		for name, b := range map[string]Booking{"pending": p, "approved": a, "fleet_rejected": f} {
			got, err := e.svc.Cancel(ctx, userA, b.ID, e.get(b.ID).Version, "")
			wantNoErr(t, name, err)
			if got.Status != StatusCancelled {
				t.Errorf("%s: %s", name, got.Status)
			}
		}
	})
	t.Run("not by others", func(t *testing.T) {
		e := newEnv(t)
		b := e.create(userA)
		_, err := e.svc.Cancel(ctx, userB, b.ID, b.Version, "")
		wantErr(t, "colleague", err, ErrNotFound)
		_, err = e.svc.Cancel(ctx, approver1, b.ID, b.Version, "")
		wantErr(t, "approver", err, ErrForbidden)
	})
	t.Run("not once the trip has started", func(t *testing.T) {
		e := newEnv(t)
		b := e.assigned("v1")
		e.clock.t = b.StartAt.Add(time.Minute)
		_, err := e.svc.Cancel(ctx, userA, b.ID, b.Version, "")
		wantErr(t, "after start", err, ErrIllegalTransition)
	})
	t.Run("not twice", func(t *testing.T) {
		e := newEnv(t)
		b := e.create(userA)
		b, _ = e.svc.Cancel(ctx, userA, b.ID, b.Version, "")
		_, err := e.svc.Cancel(ctx, userA, b.ID, b.Version, "")
		wantErr(t, "second cancel", err, ErrIllegalTransition)
	})
}

func TestComplete(t *testing.T) {
	complete := func(e *env, b Booking, in CompleteInput) (Booking, error) {
		in.Version = b.Version
		return e.svc.Complete(ctx, admin, b.ID, in)
	}

	t.Run("km_start differing from the vehicle's odometer needs a reason", func(t *testing.T) {
		e := newEnv(t)
		b := e.assigned("v1") // odometer 1000.00
		_, err := complete(e, b, CompleteInput{KMStart: 1_010_00, KMEnd: 1_050_00})
		wantErr(t, "no reason", err, ErrKMStartReasonRequired)

		got, err := complete(e, b, CompleteInput{KMStart: 1_010_00, KMEnd: 1_050_00, KMStartReason: " odometer was reset "})
		wantNoErr(t, "with reason", err)
		c := got.Completion
		if c.KMStartExpected != 1_000_00 || c.KMStartReason != "odometer was reset" || c.TotalKM() != 40_00 {
			t.Errorf("completion = %+v", c)
		}
	})
	t.Run("km_end must exceed km_start", func(t *testing.T) {
		e := newEnv(t)
		b := e.assigned("v1")
		for _, end := range []Odometer{1_000_00, 999_00} {
			_, err := complete(e, b, CompleteInput{KMStart: 1_000_00, KMEnd: end})
			if !fieldsOf(err)["km_end"] {
				t.Errorf("km_end %d: %v", end, err)
			}
		}
	})
	t.Run("non-admin cannot complete", func(t *testing.T) {
		e := newEnv(t)
		b := e.assigned("v1")
		_, err := e.svc.Complete(ctx, userA, b.ID, CompleteInput{Version: b.Version, KMStart: 1_000_00, KMEnd: 1_001_00})
		wantErr(t, "owner", err, ErrForbidden)
	})
}

func TestUpdate(t *testing.T) {
	e := newEnv(t)
	b := e.create(userA)
	purpose := "ประชุมใหม่"

	_, err := e.svc.Update(ctx, userA, b.ID, b.Version, Changes{})
	if !fieldsOf(err)["changes"] {
		t.Errorf("empty changes: %v", err)
	}
	blank := " "
	_, err = e.svc.Update(ctx, userA, b.ID, b.Version, Changes{Purpose: &blank})
	if !fieldsOf(err)["purpose"] {
		t.Errorf("blank purpose: %v", err)
	}
	soon := at(14, 16)
	end := at(14, 17)
	_, err = e.svc.Update(ctx, userA, b.ID, b.Version, Changes{StartAt: &soon, EndAt: &end})
	wantErr(t, "start moved too close", err, ErrBookingTooSoon)
	_, err = e.svc.Update(ctx, userB, b.ID, b.Version, Changes{Purpose: &purpose})
	wantErr(t, "colleague", err, ErrNotFound)
	_, err = e.svc.Update(ctx, approver1, b.ID, b.Version, Changes{Purpose: &purpose})
	wantErr(t, "approver editing someone's booking", err, ErrForbidden)

	got, err := e.svc.Update(ctx, userA, b.ID, b.Version, Changes{Purpose: &purpose})
	wantNoErr(t, "edit", err)
	if got.Purpose != purpose || got.Version != b.Version+1 || got.Status != StatusPendingApproval {
		t.Errorf("after edit: %+v", got)
	}

	// no longer editable once approved
	got, _ = e.svc.Approve(ctx, approver1, b.ID, got.Version, "")
	_, err = e.svc.Update(ctx, userA, b.ID, got.Version, Changes{Purpose: &purpose})
	wantErr(t, "edit after approval", err, ErrIllegalTransition)
}

// The use cases must not leak internal state through the returned slice.
func TestChangesDoNotAliasCallerSlices(t *testing.T) {
	e := newEnv(t)
	b := e.create(userA)
	names := []string{"a", "b"}
	got, err := e.svc.Update(ctx, userA, b.ID, b.Version, Changes{Passengers: &names})
	wantNoErr(t, "update", err)
	names[0] = "mutated"
	if got.Passengers[0] != "a" {
		t.Error("booking shares the caller's slice")
	}
}

func TestUnknownBooking(t *testing.T) {
	e := newEnv(t)
	_, err := e.svc.Approve(ctx, approver1, "missing", 1, "")
	if !errors.Is(err, ErrNotFound) {
		t.Errorf("got %v", err)
	}
}
