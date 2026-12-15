package booking

// transitions lists every allowed status change. It must stay identical to the
// rows of booking_status_transitions in api/db/migrations; TestTransitionsMatchSchema
// parses the migrations and fails on any drift. "assigned -> assigned" (reassign)
// is not a status change and is handled by the Assign use case.
var transitions = map[Status][]Status{
	StatusPendingApproval: {StatusApproved, StatusRejected, StatusCancelled},
	StatusApproved:        {StatusRejected, StatusAssigned, StatusFleetRejected, StatusCancelled},
	StatusFleetRejected:   {StatusPendingApproval, StatusCancelled},
	StatusAssigned:        {StatusCompleted, StatusCancelled},
	// completed, rejected, cancelled are terminal.
}

// CanTransition reports whether from -> to is an allowed status change.
func CanTransition(from, to Status) bool {
	for _, t := range transitions[from] {
		if t == to {
			return true
		}
	}
	return false
}

// Transitions returns all allowed (from, to) pairs.
func Transitions() [][2]Status {
	var out [][2]Status
	for from, tos := range transitions {
		for _, to := range tos {
			out = append(out, [2]Status{from, to})
		}
	}
	return out
}
