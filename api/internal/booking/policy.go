package booking

import (
	"time"

	"carbooking/internal/auth"
)

// Policy is pure: (who, which booking, when) -> what is allowed. No I/O, so it
// is cheap to test exhaustively, and the same function drives both enforcement
// in the use cases and the `allowed_actions` field the UI receives.

func isOwner(p auth.Principal, b Booking) bool { return p.UserID == b.Requester.ID }

// CanView reports whether p may see b. Callers that may not see a booking get
// ErrNotFound rather than ErrForbidden, so existence is not leaked.
//
// The list query in the store must return exactly the same set.
func CanView(p auth.Principal, b Booking) bool {
	switch p.Role {
	case auth.RoleAdmin:
		return true
	case auth.RoleApprover:
		// own organisation, plus bookings made by an approver (so another
		// approver can decide them; an approver may not decide their own).
		if p.OrgID == b.Requester.OrgID || b.Requester.Role == auth.RoleApprover {
			return true
		}
	case auth.RoleDriver:
		if b.Assignment != nil && b.Assignment.DriverID == p.UserID {
			return true
		}
	}
	return isOwner(p, b)
}

// canDecide: may p approve/reject b (ignoring status)?
//   - an approver of the requester's organisation;
//   - if the requester is themselves an approver: any other approver, or an admin.
func canDecide(p auth.Principal, b Booking) bool {
	requesterIsApprover := b.Requester.Role == auth.RoleApprover
	switch p.Role {
	case auth.RoleApprover:
		return p.OrgID == b.Requester.OrgID || requesterIsApprover
	case auth.RoleAdmin:
		return requesterIsApprover
	}
	return false
}

// checkPermission answers "is this person the right kind of person", ignoring
// the booking's current status.
func checkPermission(p auth.Principal, b Booking, a Action) error {
	owner := isOwner(p, b)
	switch a {
	case ActionEdit, ActionResubmit, ActionCancel:
		if !owner {
			return ErrForbidden
		}
	case ActionApprove, ActionReject:
		if owner {
			if p.Role == auth.RoleApprover || p.Role == auth.RoleAdmin {
				return ErrSelfApproval
			}
			return ErrForbidden
		}
		if !canDecide(p, b) {
			return ErrForbidden
		}
	case ActionFleetReject, ActionAssign, ActionComplete:
		if p.Role != auth.RoleAdmin {
			return ErrForbidden
		}
	default:
		return ErrForbidden
	}
	return nil
}

// checkState answers "does the booking's current state allow this action now".
func checkState(b Booking, a Action, now time.Time) error {
	var ok bool
	switch a {
	case ActionEdit:
		ok = b.Status == StatusPendingApproval || b.Status == StatusFleetRejected
	case ActionApprove:
		ok = b.Status == StatusPendingApproval
	case ActionReject:
		// pending: reject; approved: the approver withdraws (before assignment only)
		ok = b.Status == StatusPendingApproval || b.Status == StatusApproved
	case ActionFleetReject:
		ok = b.Status == StatusApproved
	case ActionResubmit:
		ok = b.Status == StatusFleetRejected
	case ActionAssign:
		ok = b.Status == StatusApproved || b.Status == StatusAssigned // assigned = reassign
	case ActionCancel:
		// any live state, but only before the trip starts
		switch b.Status {
		case StatusPendingApproval, StatusApproved, StatusFleetRejected, StatusAssigned:
			ok = now.Before(b.StartAt)
		}
	case ActionComplete:
		ok = b.Status == StatusAssigned
	}
	if !ok {
		return ErrIllegalTransition
	}
	return nil
}

// Check combines both checks. Permission is checked first so that a caller
// without the right is told "forbidden" instead of learning the status.
func Check(p auth.Principal, b Booking, a Action, now time.Time) error {
	if err := checkPermission(p, b, a); err != nil {
		return err
	}
	return checkState(b, a, now)
}

// AllowedActions lists what p may do to b right now (empty if p cannot see b).
func AllowedActions(p auth.Principal, b Booking, now time.Time) []Action {
	if !CanView(p, b) {
		return nil
	}
	var out []Action
	for _, a := range allActions {
		if Check(p, b, a, now) == nil {
			out = append(out, a)
		}
	}
	return out
}
