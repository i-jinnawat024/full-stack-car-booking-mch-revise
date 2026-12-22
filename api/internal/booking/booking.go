// Package booking is the heart of the system: booking types, the state
// machine, who-may-do-what (policy), time rules and the use cases that tie
// them together. It knows nothing about HTTP or SQL; the store and httpapi
// packages depend on it, never the other way round.
package booking

import (
	"time"

	"carbooking/internal/auth"
)

// Status mirrors the booking_status enum in api/db/migrations.
type Status string

const (
	StatusPendingApproval Status = "pending_approval"
	StatusApproved        Status = "approved"
	StatusFleetRejected   Status = "fleet_rejected"
	StatusAssigned        Status = "assigned"
	StatusCompleted       Status = "completed"
	StatusRejected        Status = "rejected"
	StatusCancelled       Status = "cancelled"
)

// Action is something a caller may do to a booking (openapi BookingAction).
type Action string

const (
	ActionEdit        Action = "edit"
	ActionApprove     Action = "approve"
	ActionReject      Action = "reject"
	ActionFleetReject Action = "fleet_reject"
	ActionResubmit    Action = "resubmit"
	ActionAssign      Action = "assign"
	ActionCancel      Action = "cancel"
	ActionComplete    Action = "complete"
)

var allActions = []Action{
	ActionEdit, ActionApprove, ActionReject, ActionFleetReject,
	ActionResubmit, ActionAssign, ActionCancel, ActionComplete,
}

// EventType mirrors the booking_event_type enum.
type EventType string

const (
	EventSubmitted     EventType = "submitted"
	EventEdited        EventType = "edited"
	EventApproved      EventType = "approved"
	EventRejected      EventType = "rejected"
	EventFleetRejected EventType = "fleet_rejected"
	EventResubmitted   EventType = "resubmitted"
	EventAssigned      EventType = "assigned"
	EventReassigned    EventType = "reassigned"
	EventCancelled     EventType = "cancelled"
	EventCompleted     EventType = "completed"
)

// Odometer is a distance in hundredths of a kilometre. Fixed-point so that
// "km_start differs from the suggestion" and total = end - start are exact
// (the column is numeric(10,2); float64 would not compare reliably).
type Odometer int64

// Requester is the snapshot of the person who booked, taken at submission.
// Role is NOT part of the stored snapshot: the store joins it from users,
// and policy needs it to decide who may approve a booking made by an approver.
type Requester struct {
	ID      string
	Name    string
	OrgID   string
	OrgName string
	Mobile  string
	Role    auth.Role
}

type Overtime struct {
	Requested bool
	Detail    string // required when Requested
}

// Details are the fields the requester controls.
type Details struct {
	Purpose     string
	Origin      string
	Destination string
	StartAt     time.Time
	EndAt       time.Time
	Passengers  []string
	Overtime    Overtime
}

// Assignment is what the fleet admin chose. Present only while the booking is
// assigned or completed; cancelling clears it, which releases the vehicle and
// driver (the DB exclusion constraints only count status = 'assigned').
type Assignment struct {
	VehicleID      string
	VehiclePlate   string
	DriverID       string
	DriverName     string
	DriverMobile   string // the driver's current number, read from their profile by the store; not a snapshot
	FleetAdminID   string
	FleetAdminName string
	AssignedAt     time.Time
}

type Completion struct {
	KMStart         Odometer
	KMStartExpected Odometer // vehicle's last odometer when closing
	KMStartReason   string   // required when KMStart != KMStartExpected
	KMEnd           Odometer
	CompletedAt     time.Time
}

func (c Completion) TotalKM() Odometer { return c.KMEnd - c.KMStart }

type Booking struct {
	ID      string
	No      string // "2026-17"
	Status  Status
	Version int // optimistic concurrency token

	Requester Requester
	Details

	ApproverID   string
	ApproverName string
	ApprovedAt   time.Time

	Assignment *Assignment
	Completion *Completion

	CreatedAt time.Time
	UpdatedAt time.Time
}

// Event is one row of the audit trail (booking_events).
type Event struct {
	ID        int64 // set by the DB; zero on events not yet saved
	BookingID string
	Type      EventType
	From      Status // empty for the first event
	To        Status
	ActorID   string
	ActorName string
	Note      string
	At        time.Time
}
