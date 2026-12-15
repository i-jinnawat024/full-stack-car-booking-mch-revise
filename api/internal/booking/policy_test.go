package booking

import (
	"reflect"
	"testing"
	"time"

	"carbooking/internal/auth"
)

func bookingFor(requester auth.Principal, status Status) Booking {
	b := Booking{
		ID: "b1", Status: status, Version: 1, Details: validDetails(),
		Requester: Requester{ID: requester.UserID, Name: requester.Name, OrgID: requester.OrgID, Role: requester.Role},
	}
	if status == StatusAssigned || status == StatusCompleted {
		b.Assignment = &Assignment{VehicleID: "v1", DriverID: "d1"}
	}
	return b
}

func TestAllowedActions(t *testing.T) {
	before := testNow // trip starts in 2 days
	after := at(16, 10)

	tests := []struct {
		name   string
		p      auth.Principal
		req    auth.Principal // who made the booking
		status Status
		now    time.Time
		want   []Action
	}{
		// owner
		{"owner pending", userA, userA, StatusPendingApproval, before, []Action{ActionEdit, ActionCancel}},
		{"owner approved", userA, userA, StatusApproved, before, []Action{ActionCancel}},
		{"owner fleet_rejected", userA, userA, StatusFleetRejected, before, []Action{ActionEdit, ActionResubmit, ActionCancel}},
		{"owner assigned", userA, userA, StatusAssigned, before, []Action{ActionCancel}},
		{"owner assigned but trip started", userA, userA, StatusAssigned, after, nil},
		{"owner pending but trip started", userA, userA, StatusPendingApproval, after, []Action{ActionEdit}},
		// approver of the same org
		{"approver pending", approver1, userA, StatusPendingApproval, before, []Action{ActionApprove, ActionReject}},
		{"approver can withdraw before assignment", approver1, userA, StatusApproved, before, []Action{ActionReject}},
		{"approver cannot touch assigned", approver1, userA, StatusAssigned, before, nil},
		{"approver of another org sees nothing", approver2, userA, StatusPendingApproval, before, nil},
		// admin / fleet
		{"admin pending: nothing (not the requester's approver)", admin, userA, StatusPendingApproval, before, nil},
		{"admin approved", admin, userA, StatusApproved, before, []Action{ActionFleetReject, ActionAssign}},
		{"admin assigned", admin, userA, StatusAssigned, before, []Action{ActionAssign, ActionComplete}},
		{"admin completed", admin, userA, StatusCompleted, before, nil},
		// approver as requester
		{"approver cannot approve own", approver1, approver1, StatusPendingApproval, before, []Action{ActionEdit, ActionCancel}},
		{"peer approver same org can approve", approver3, approver1, StatusPendingApproval, before, []Action{ActionApprove, ActionReject}},
		{"approver of other org can approve", approver2, approver1, StatusPendingApproval, before, []Action{ActionApprove, ActionReject}},
		{"admin can approve an approver's booking", admin, approver1, StatusPendingApproval, before, []Action{ActionApprove, ActionReject}},
		// admin as requester
		{"admin cannot approve own", admin, admin, StatusPendingApproval, before, []Action{ActionEdit, ActionCancel}},
		// others
		{"colleague without a role sees nothing", userB, userA, StatusPendingApproval, before, nil},
		{"driver assigned to it can view but not act", driver1, userA, StatusAssigned, before, nil},
	}
	for _, tc := range tests {
		got := AllowedActions(tc.p, bookingFor(tc.req, tc.status), tc.now)
		if !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: got %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestCheckErrors(t *testing.T) {
	pending := bookingFor(userA, StatusPendingApproval)
	approvedByApprover := bookingFor(approver1, StatusPendingApproval)
	tests := []struct {
		name string
		p    auth.Principal
		b    Booking
		a    Action
		want error
	}{
		{"approver approving own booking", approver1, approvedByApprover, ActionApprove, ErrSelfApproval},
		{"admin approving own booking", admin, bookingFor(admin, StatusPendingApproval), ActionReject, ErrSelfApproval},
		{"plain user approving own booking", userA, pending, ActionApprove, ErrForbidden},
		{"user assigning", userA, bookingFor(userA, StatusApproved), ActionAssign, ErrForbidden},
		{"colleague cancelling", userB, pending, ActionCancel, ErrForbidden},
		{"right person, wrong status", approver1, bookingFor(userA, StatusApproved), ActionApprove, ErrIllegalTransition},
		{"permission is reported before status", userB, bookingFor(userA, StatusCompleted), ActionCancel, ErrForbidden},
		{"unknown action", admin, pending, Action("explode"), ErrForbidden},
	}
	for _, tc := range tests {
		wantErr(t, tc.name, Check(tc.p, tc.b, tc.a, testNow), tc.want)
	}
}

func TestCanView(t *testing.T) {
	assigned := bookingFor(userA, StatusAssigned)
	tests := []struct {
		name string
		p    auth.Principal
		b    Booking
		want bool
	}{
		{"owner", userA, bookingFor(userA, StatusPendingApproval), true},
		{"colleague", userB, bookingFor(userA, StatusPendingApproval), false},
		{"approver same org", approver1, bookingFor(userA, StatusPendingApproval), true},
		{"approver other org", approver2, bookingFor(userA, StatusPendingApproval), false},
		{"approver other org, requester is an approver", approver2, bookingFor(approver1, StatusPendingApproval), true},
		{"admin", admin, bookingFor(userA, StatusCancelled), true},
		{"assigned driver", driver1, assigned, true},
		{"another driver", auth.Principal{UserID: "d2", Role: auth.RoleDriver}, assigned, false},
		{"driver before assignment", driver1, bookingFor(userA, StatusApproved), false},
	}
	for _, tc := range tests {
		if got := CanView(tc.p, tc.b); got != tc.want {
			t.Errorf("%s: got %v, want %v", tc.name, got, tc.want)
		}
	}
}

// Every action the policy offers must correspond to a transition the state
// machine allows, and finished bookings offer nothing to anyone.
func TestPolicyAgreesWithStateMachine(t *testing.T) {
	targets := map[Action]Status{
		ActionApprove: StatusApproved, ActionReject: StatusRejected, ActionFleetReject: StatusFleetRejected,
		ActionResubmit: StatusPendingApproval, ActionAssign: StatusAssigned,
		ActionCancel: StatusCancelled, ActionComplete: StatusCompleted,
	}
	people := []auth.Principal{userA, userB, approver1, approver2, approver3, admin, driver1}
	statuses := []Status{StatusPendingApproval, StatusApproved, StatusFleetRejected, StatusAssigned,
		StatusCompleted, StatusRejected, StatusCancelled}

	for _, st := range statuses {
		for _, requester := range []auth.Principal{userA, approver1, admin} {
			for _, p := range people {
				for _, a := range AllowedActions(p, bookingFor(requester, st), testNow) {
					if a == ActionEdit {
						continue // edits keep the status
					}
					to := targets[a]
					if to != st && !CanTransition(st, to) {
						t.Errorf("%s may %q a %s booking, but %s -> %s is not a transition", p.UserID, a, st, st, to)
					}
				}
			}
		}
	}
	for _, st := range []Status{StatusCompleted, StatusRejected, StatusCancelled} {
		for _, p := range people {
			if got := AllowedActions(p, bookingFor(userA, st), testNow); len(got) != 0 {
				t.Errorf("%s booking is final but %s may %v", st, p.UserID, got)
			}
		}
	}
}
