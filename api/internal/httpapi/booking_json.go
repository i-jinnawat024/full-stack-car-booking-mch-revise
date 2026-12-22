package httpapi

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"carbooking/internal/booking"
	"carbooking/internal/platform/apperr"
)

// ----------------------------------------------------------------- output

type requesterJSON struct {
	ID               string `json:"id"`
	Name             string `json:"name"`
	OrganizationID   string `json:"organization_id"`
	OrganizationName string `json:"organization_name"`
	Mobile           string `json:"mobile"`
}

type overtimeJSON struct {
	Requested bool    `json:"requested"`
	Detail    *string `json:"detail"`
}

type approvalJSON struct {
	ApproverID   string    `json:"approver_id,omitempty"`
	ApproverName string    `json:"approver_name"`
	ApprovedAt   time.Time `json:"approved_at"`
}

type assignmentJSON struct {
	VehicleID      string    `json:"vehicle_id"`
	VehiclePlate   string    `json:"vehicle_plate"`
	DriverID       string    `json:"driver_id"`
	DriverName     string    `json:"driver_name"`
	DriverMobile   string    `json:"driver_mobile"`
	FleetAdminID   string    `json:"fleet_admin_id,omitempty"`
	FleetAdminName string    `json:"fleet_admin_name"`
	AssignedAt     time.Time `json:"assigned_at"`
}

type completionJSON struct {
	KMStart       json.Number `json:"km_start"`
	KMEnd         json.Number `json:"km_end"`
	TotalKM       json.Number `json:"total_km"`
	OverrideReson *string     `json:"km_start_override_reason"`
	CompletedAt   time.Time   `json:"completed_at"`
}

type bookingJSON struct {
	ID               string          `json:"id"`
	BookingNo        string          `json:"booking_no"`
	Status           string          `json:"status"`
	Version          int             `json:"version"`
	Requester        requesterJSON   `json:"requester"`
	Purpose          string          `json:"purpose"`
	Origin           string          `json:"origin"`
	Destination      string          `json:"destination"`
	StartAt          time.Time       `json:"start_at"`
	EndAt            time.Time       `json:"end_at"`
	Passengers       []string        `json:"passengers"`
	PassengerCount   int             `json:"passenger_count"`
	Overtime         overtimeJSON    `json:"overtime_compensation"`
	Approval         *approvalJSON   `json:"approval"`
	Assignment       *assignmentJSON `json:"assignment"`
	Completion       *completionJSON `json:"completion"`
	KMStartSuggested *json.Number    `json:"km_start_suggested"`
	LastNote         *string         `json:"last_note"`
	AllowedActions   []string        `json:"allowed_actions"`
	CreatedAt        time.Time       `json:"created_at"`
	UpdatedAt        time.Time       `json:"updated_at"`
}

type eventJSON struct {
	ID         int64     `json:"id"`
	At         time.Time `json:"at"`
	EventType  string    `json:"event_type"`
	FromStatus *string   `json:"from_status"`
	ToStatus   string    `json:"to_status"`
	ActorName  string    `json:"actor_name"`
	Note       *string   `json:"note"`
}

type bookingDetailJSON struct {
	bookingJSON
	Events []eventJSON `json:"events"`
}

type summaryJSON struct {
	ID                        string    `json:"id"`
	BookingNo                 string    `json:"booking_no"`
	Status                    string    `json:"status"`
	Version                   int       `json:"version"`
	RequesterName             string    `json:"requester_name"`
	RequesterOrganizationName string    `json:"requester_organization_name"`
	Purpose                   string    `json:"purpose"`
	StartAt                   time.Time `json:"start_at"`
	EndAt                     time.Time `json:"end_at"`
	PassengerCount            int       `json:"passenger_count"`
	VehiclePlate              *string   `json:"vehicle_plate"`
	DriverName                *string   `json:"driver_name"`
	AllowedActions            []string  `json:"allowed_actions"`
	CreatedAt                 time.Time `json:"created_at"`
}

type pageJSON struct {
	Items        []summaryJSON  `json:"items"`
	Page         int            `json:"page"`
	PageSize     int            `json:"page_size"`
	Total        int            `json:"total"`
	StatusCounts map[string]int `json:"status_counts"`
}

// odoOut renders hundredths of a km as an exact decimal ("12.30"), never via float.
func odoOut(o booking.Odometer) json.Number {
	sign := ""
	if o < 0 {
		sign, o = "-", -o
	}
	return json.Number(fmt.Sprintf("%s%d.%02d", sign, o/100, o%100))
}

func strPtr(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func actionsOut(in []booking.Action) []string {
	out := make([]string, len(in)) // never null: the UI iterates it
	for i, a := range in {
		out[i] = string(a)
	}
	return out
}

func toBookingJSON(d booking.Detail) bookingJSON {
	b := d.Booking
	j := bookingJSON{
		ID: b.ID, BookingNo: b.No, Status: string(b.Status), Version: b.Version,
		Requester: requesterJSON{
			ID: b.Requester.ID, Name: b.Requester.Name, OrganizationID: b.Requester.OrgID,
			OrganizationName: b.Requester.OrgName, Mobile: b.Requester.Mobile,
		},
		Purpose: b.Purpose, Origin: b.Origin, Destination: b.Destination,
		StartAt: b.StartAt.UTC(), EndAt: b.EndAt.UTC(),
		Passengers:     append([]string{}, b.Passengers...),
		PassengerCount: len(b.Passengers),
		Overtime:       overtimeJSON{Requested: b.Overtime.Requested, Detail: strPtr(b.Overtime.Detail)},
		LastNote:       strPtr(d.LastNote),
		AllowedActions: actionsOut(d.AllowedActions),
		CreatedAt:      b.CreatedAt.UTC(), UpdatedAt: b.UpdatedAt.UTC(),
	}
	if !b.ApprovedAt.IsZero() {
		j.Approval = &approvalJSON{ApproverID: b.ApproverID, ApproverName: b.ApproverName, ApprovedAt: b.ApprovedAt.UTC()}
	}
	if a := b.Assignment; a != nil {
		j.Assignment = &assignmentJSON{
			VehicleID: a.VehicleID, VehiclePlate: a.VehiclePlate, DriverID: a.DriverID, DriverName: a.DriverName, DriverMobile: a.DriverMobile,
			FleetAdminID: a.FleetAdminID, FleetAdminName: a.FleetAdminName, AssignedAt: a.AssignedAt.UTC(),
		}
	}
	if c := b.Completion; c != nil {
		j.Completion = &completionJSON{
			KMStart: odoOut(c.KMStart), KMEnd: odoOut(c.KMEnd), TotalKM: odoOut(c.TotalKM()),
			OverrideReson: strPtr(c.KMStartReason), CompletedAt: c.CompletedAt.UTC(),
		}
	}
	if d.KMStartSuggested != nil {
		n := odoOut(*d.KMStartSuggested)
		j.KMStartSuggested = &n
	}
	return j
}

func toDetailJSON(d booking.Detail) bookingDetailJSON {
	out := bookingDetailJSON{bookingJSON: toBookingJSON(d), Events: make([]eventJSON, len(d.Events))}
	for i, e := range d.Events {
		var from *string
		if e.From != "" {
			f := string(e.From)
			from = &f
		}
		out.Events[i] = eventJSON{
			ID: e.ID, At: e.At.UTC(), EventType: string(e.Type), FromStatus: from,
			ToStatus: string(e.To), ActorName: e.ActorName, Note: strPtr(e.Note),
		}
	}
	return out
}

func toPageJSON(p booking.Page) pageJSON {
	out := pageJSON{
		Items: make([]summaryJSON, len(p.Items)), Page: p.Page, PageSize: p.PageSize, Total: p.Total,
		StatusCounts: make(map[string]int, len(p.StatusCounts)),
	}
	for s, n := range p.StatusCounts {
		out.StatusCounts[string(s)] = n
	}
	for i, v := range p.Items {
		b := v.Booking
		var plate, driver *string
		if b.Assignment != nil {
			plate, driver = strPtr(b.Assignment.VehiclePlate), strPtr(b.Assignment.DriverName)
		}
		out.Items[i] = summaryJSON{
			ID: b.ID, BookingNo: b.No, Status: string(b.Status), Version: b.Version,
			RequesterName: b.Requester.Name, RequesterOrganizationName: b.Requester.OrgName,
			Purpose: b.Purpose, StartAt: b.StartAt.UTC(), EndAt: b.EndAt.UTC(),
			PassengerCount: len(b.Passengers), VehiclePlate: plate, DriverName: driver,
			AllowedActions: actionsOut(v.AllowedActions), CreatedAt: b.CreatedAt.UTC(),
		}
	}
	return out
}

// ------------------------------------------------------------------ input

// odometerIn reads a JSON number with at most two decimals into hundredths of
// a km without going through float64 (0.1 + 0.2 style surprises).
type odometerIn booking.Odometer

var odometerRE = regexp.MustCompile(`^-?[0-9]{1,8}(\.[0-9]{1,2})?$`)

const odometerHint = "must be a number with at most 2 decimals and at most 8 integer digits"

func (o *odometerIn) UnmarshalJSON(b []byte) error {
	s := string(b)
	if !odometerRE.MatchString(s) { // also rejects strings, exponents, null-like text
		return &inputError{odometerHint}
	}
	neg := strings.HasPrefix(s, "-")
	s = strings.TrimPrefix(s, "-")
	whole, frac, _ := strings.Cut(s, ".")
	for len(frac) < 2 {
		frac += "0"
	}
	w, _ := strconv.ParseInt(whole, 10, 64)
	f, _ := strconv.ParseInt(frac, 10, 64)
	v := w*100 + f
	if neg {
		v = -v
	}
	*o = odometerIn(v)
	return nil
}

type overtimeIn struct {
	Requested *bool   `json:"requested"`
	Detail    *string `json:"detail"`
}

type changesIn struct {
	Purpose       *string     `json:"purpose"`
	Origin        *string     `json:"origin"`
	Destination   *string     `json:"destination"`
	StartAt       *time.Time  `json:"start_at"`
	EndAt         *time.Time  `json:"end_at"`
	Passengers    *[]string   `json:"passengers"`
	Overtime      *overtimeIn `json:"overtime_compensation"`
	ContactMobile *string     `json:"contact_mobile"`
}

func (c changesIn) toChanges(v *validator, prefix string) booking.Changes {
	out := booking.Changes{
		Purpose: c.Purpose, Origin: c.Origin, Destination: c.Destination,
		StartAt: c.StartAt, EndAt: c.EndAt, Passengers: c.Passengers, ContactMobile: c.ContactMobile,
	}
	if c.Overtime != nil {
		o, ok := overtimeFrom(*c.Overtime, v, prefix+"overtime_compensation")
		if ok {
			out.Overtime = &o
		}
	}
	return out
}

func overtimeFrom(in overtimeIn, v *validator, field string) (booking.Overtime, bool) {
	if in.Requested == nil {
		v.add(field+".requested", "required")
		return booking.Overtime{}, false
	}
	o := booking.Overtime{Requested: *in.Requested}
	if in.Detail != nil {
		o.Detail = *in.Detail
	}
	return o, true
}

type createIn struct {
	Purpose       string      `json:"purpose"`
	Origin        string      `json:"origin"`
	Destination   string      `json:"destination"`
	StartAt       *time.Time  `json:"start_at"`
	EndAt         *time.Time  `json:"end_at"`
	Passengers    []string    `json:"passengers"`
	Overtime      *overtimeIn `json:"overtime_compensation"`
	ContactMobile string      `json:"contact_mobile"`
}

func (c createIn) toInput(v *validator) booking.CreateInput {
	in := booking.CreateInput{
		Details: booking.Details{
			Purpose: c.Purpose, Origin: c.Origin, Destination: c.Destination, Passengers: c.Passengers,
		},
		ContactMobile: c.ContactMobile,
	}
	if c.StartAt != nil {
		in.StartAt = *c.StartAt
	}
	if c.EndAt != nil {
		in.EndAt = *c.EndAt
	}
	if c.Overtime == nil {
		v.add("overtime_compensation", "required")
	} else if o, ok := overtimeFrom(*c.Overtime, v, "overtime_compensation"); ok {
		in.Overtime = o
	}
	return in
}

// validator collects field errors so one response reports all of them.
type validator struct{ fields []booking.FieldError }

func (v *validator) add(field, msg string) {
	v.fields = append(v.fields, booking.FieldError{Field: field, Message: msg})
}

func (v *validator) err() error {
	if len(v.fields) == 0 {
		return nil
	}
	return &booking.ValidationError{Fields: v.fields}
}

// version checks the optimistic-concurrency token every command carries.
func (v *validator) version(p *int) int {
	switch {
	case p == nil:
		v.add("version", "required")
		return 0
	case *p < 1:
		v.add("version", "must be 1 or more")
		return 0
	}
	return *p
}

func (v *validator) maxLen(field, s string, max int) {
	if utf8.RuneCountInString(s) > max {
		v.add(field, fmt.Sprintf("must be at most %d characters", max))
	}
}

func isUUID(s string) bool { return apperr.IsUUID(s) }

func (v *validator) uuid(field, s string) {
	switch {
	case s == "":
		v.add(field, "required")
	case !isUUID(s):
		v.add(field, "must be a UUID")
	}
}
