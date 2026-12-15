package httpapi

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"time"

	"carbooking/internal/auth"
	"carbooking/internal/booking"
)

// BookingCommands is what the HTTP layer needs from *booking.Service.
type BookingCommands interface {
	Create(ctx context.Context, p auth.Principal, in booking.CreateInput) (booking.Booking, error)
	Update(ctx context.Context, p auth.Principal, id string, version int, c booking.Changes) (booking.Booking, error)
	Approve(ctx context.Context, p auth.Principal, id string, version int, note string) (booking.Booking, error)
	Reject(ctx context.Context, p auth.Principal, id string, version int, note string) (booking.Booking, error)
	FleetReject(ctx context.Context, p auth.Principal, id string, version int, note string) (booking.Booking, error)
	Resubmit(ctx context.Context, p auth.Principal, id string, version int, c *booking.Changes) (booking.Booking, error)
	Assign(ctx context.Context, p auth.Principal, id string, in booking.AssignInput) (booking.Booking, error)
	Cancel(ctx context.Context, p auth.Principal, id string, version int, note string) (booking.Booking, error)
	Complete(ctx context.Context, p auth.Principal, id string, in booking.CompleteInput) (booking.Booking, error)
}

// BookingQueries is what the HTTP layer needs from *booking.Queries.
type BookingQueries interface {
	Get(ctx context.Context, p auth.Principal, id string) (booking.Detail, error)
	List(ctx context.Context, p auth.Principal, q booking.ListQuery) (booking.Page, error)
	Present(ctx context.Context, p auth.Principal, b booking.Booking) (booking.Detail, error)
	AssignmentOptions(ctx context.Context, p auth.Principal, id string) (booking.AssignmentOptions, error)
	Calendar(ctx context.Context, p auth.Principal, from, to time.Time) ([]booking.CalendarEvent, error)
	Dashboard(ctx context.Context, p auth.Principal) (booking.Dashboard, error)
}

const (
	maxNote   = 1000
	maxReason = 500
)

func (s *server) registerBookingRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/bookings", s.authed(s.listBookings))
	mux.HandleFunc("POST /api/v1/bookings", s.authed(s.createBooking))
	mux.HandleFunc("GET /api/v1/bookings/{bookingId}", s.authed(s.getBooking))
	mux.HandleFunc("PATCH /api/v1/bookings/{bookingId}", s.authed(s.updateBooking))
	mux.HandleFunc("POST /api/v1/bookings/{bookingId}/approve", s.authed(s.approveBooking))
	mux.HandleFunc("POST /api/v1/bookings/{bookingId}/reject", s.authed(s.rejectBooking))
	mux.HandleFunc("POST /api/v1/bookings/{bookingId}/fleet-reject", s.authed(s.fleetRejectBooking))
	mux.HandleFunc("POST /api/v1/bookings/{bookingId}/resubmit", s.authed(s.resubmitBooking))
	mux.HandleFunc("GET /api/v1/calendar/events", s.authed(s.calendarEvents))
	mux.HandleFunc("GET /api/v1/dashboard", s.authed(s.dashboard))
	mux.HandleFunc("GET /api/v1/bookings/{bookingId}/assignment-options", s.authed(s.assignmentOptions))
	mux.HandleFunc("POST /api/v1/bookings/{bookingId}/assign", s.authed(s.assignBooking))
	mux.HandleFunc("POST /api/v1/bookings/{bookingId}/cancel", s.authed(s.cancelBooking))
	mux.HandleFunc("POST /api/v1/bookings/{bookingId}/complete", s.authed(s.completeBooking))
}

// bookingID reads the path id. Anything that is not a UUID cannot exist, so it
// is a 404 without a database round trip (same answer as a booking you may not see).
func (s *server) bookingID(w http.ResponseWriter, r *http.Request) (string, bool) {
	id := r.PathValue("bookingId")
	if !isUUID(id) {
		s.fail(w, r, booking.ErrNotFound)
		return "", false
	}
	return id, true
}

// respond renders the booking a command returned, with the caller's
// allowed_actions. If rendering fails after the command succeeded the client
// gets a 500 although the change was saved; reloading shows the truth.
func (s *server) respond(w http.ResponseWriter, r *http.Request, p auth.Principal, status int, b booking.Booking) {
	d, err := s.queries.Present(r.Context(), p, b)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, status, toBookingJSON(d))
}

// ------------------------------------------------------------------- reads

func (s *server) listBookings(w http.ResponseWriter, r *http.Request, sess auth.Session) {
	q := r.URL.Query()
	v := &validator{}
	in := booking.ListQuery{Search: q.Get("q"), Sort: booking.Sort(q.Get("sort")), OrgID: q.Get("organization_id")}
	for _, st := range q["status"] {
		in.Statuses = append(in.Statuses, booking.Status(st))
	}
	if in.OrgID != "" && !isUUID(in.OrgID) {
		v.add("organization_id", "must be a UUID")
	}
	atoi := func(field string, dst *int) {
		if raw := q.Get(field); raw != "" {
			n, err := strconv.Atoi(raw)
			if err != nil {
				v.add(field, "must be a whole number")
				return
			}
			*dst = n
		}
	}
	atoi("page", &in.Page)
	atoi("page_size", &in.PageSize)
	for field, dst := range map[string]*time.Time{"start_from": &in.StartFrom, "start_to": &in.StartTo} {
		if raw := q.Get(field); raw != "" {
			t, err := time.Parse(time.RFC3339, raw)
			if err != nil {
				v.add(field, "must be an RFC 3339 timestamp with a UTC offset")
				continue
			}
			*dst = t
		}
	}
	if err := v.err(); err != nil {
		s.fail(w, r, err)
		return
	}
	// A '+' in a query string is a space unless encoded; that is the client's job,
	// and the RFC 3339 parse above rejects the mangled value instead of guessing.
	page, err := s.queries.List(r.Context(), sess.Account.Principal(), in)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toPageJSON(page))
}

func (s *server) getBooking(w http.ResponseWriter, r *http.Request, sess auth.Session) {
	id, ok := s.bookingID(w, r)
	if !ok {
		return
	}
	d, err := s.queries.Get(r.Context(), sess.Account.Principal(), id)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toDetailJSON(d))
}

// ---------------------------------------------------------------- commands

func (s *server) createBooking(w http.ResponseWriter, r *http.Request, sess auth.Session) {
	var body createIn
	if err := decodeJSON(w, r, &body); err != nil {
		s.fail(w, r, err)
		return
	}
	v := &validator{}
	in := body.toInput(v)
	if err := v.err(); err != nil {
		s.fail(w, r, err)
		return
	}
	p := sess.Account.Principal()
	b, err := s.commands.Create(r.Context(), p, in)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	w.Header().Set("Location", "/api/v1/bookings/"+b.ID)
	s.respond(w, r, p, http.StatusCreated, b)
}

func (s *server) updateBooking(w http.ResponseWriter, r *http.Request, sess auth.Session) {
	id, ok := s.bookingID(w, r)
	if !ok {
		return
	}
	var body struct {
		Version *int       `json:"version"`
		Changes *changesIn `json:"changes"`
	}
	if err := decodeJSON(w, r, &body); err != nil {
		s.fail(w, r, err)
		return
	}
	v := &validator{}
	version := v.version(body.Version)
	var changes booking.Changes
	if body.Changes == nil {
		v.add("changes", "required")
	} else {
		changes = body.Changes.toChanges(v, "")
	}
	if err := v.err(); err != nil {
		s.fail(w, r, err)
		return
	}
	p := sess.Account.Principal()
	b, err := s.commands.Update(r.Context(), p, id, version, changes)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.respond(w, r, p, http.StatusOK, b)
}

type noteCommand func(ctx context.Context, p auth.Principal, id string, version int, note string) (booking.Booking, error)

// noteHandler serves approve / reject / fleet-reject / cancel: {version, note}.
func (s *server) noteHandler(required bool, run noteCommand) authedHandler {
	return func(w http.ResponseWriter, r *http.Request, sess auth.Session) {
		id, ok := s.bookingID(w, r)
		if !ok {
			return
		}
		var body struct {
			Version *int    `json:"version"`
			Note    *string `json:"note"`
		}
		if err := decodeJSON(w, r, &body); err != nil {
			s.fail(w, r, err)
			return
		}
		v := &validator{}
		version := v.version(body.Version)
		note := ""
		if body.Note != nil {
			note = *body.Note
			v.maxLen("note", note, maxNote)
		}
		if required && strings.TrimSpace(note) == "" {
			v.add("note", "required")
		}
		if err := v.err(); err != nil {
			s.fail(w, r, err)
			return
		}
		p := sess.Account.Principal()
		b, err := run(r.Context(), p, id, version, note)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		s.respond(w, r, p, http.StatusOK, b)
	}
}

func (s *server) approveBooking(w http.ResponseWriter, r *http.Request, sess auth.Session) {
	s.noteHandler(false, s.commands.Approve)(w, r, sess)
}
func (s *server) rejectBooking(w http.ResponseWriter, r *http.Request, sess auth.Session) {
	s.noteHandler(true, s.commands.Reject)(w, r, sess)
}
func (s *server) fleetRejectBooking(w http.ResponseWriter, r *http.Request, sess auth.Session) {
	s.noteHandler(true, s.commands.FleetReject)(w, r, sess)
}
func (s *server) cancelBooking(w http.ResponseWriter, r *http.Request, sess auth.Session) {
	s.noteHandler(false, s.commands.Cancel)(w, r, sess)
}

func (s *server) resubmitBooking(w http.ResponseWriter, r *http.Request, sess auth.Session) {
	id, ok := s.bookingID(w, r)
	if !ok {
		return
	}
	var body struct {
		Version *int       `json:"version"`
		Changes *changesIn `json:"changes"`
	}
	if err := decodeJSON(w, r, &body); err != nil {
		s.fail(w, r, err)
		return
	}
	v := &validator{}
	version := v.version(body.Version)
	var changes *booking.Changes
	if body.Changes != nil {
		c := body.Changes.toChanges(v, "")
		changes = &c
	}
	if err := v.err(); err != nil {
		s.fail(w, r, err)
		return
	}
	p := sess.Account.Principal()
	b, err := s.commands.Resubmit(r.Context(), p, id, version, changes)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.respond(w, r, p, http.StatusOK, b)
}

func (s *server) assignBooking(w http.ResponseWriter, r *http.Request, sess auth.Session) {
	id, ok := s.bookingID(w, r)
	if !ok {
		return
	}
	var body struct {
		Version   *int   `json:"version"`
		VehicleID string `json:"vehicle_id"`
		DriverID  string `json:"driver_id"`
	}
	if err := decodeJSON(w, r, &body); err != nil {
		s.fail(w, r, err)
		return
	}
	v := &validator{}
	in := booking.AssignInput{Version: v.version(body.Version), VehicleID: body.VehicleID, DriverID: body.DriverID}
	v.uuid("vehicle_id", body.VehicleID)
	v.uuid("driver_id", body.DriverID)
	if err := v.err(); err != nil {
		s.fail(w, r, err)
		return
	}
	p := sess.Account.Principal()
	b, err := s.commands.Assign(r.Context(), p, id, in)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.respond(w, r, p, http.StatusOK, b)
}

func (s *server) completeBooking(w http.ResponseWriter, r *http.Request, sess auth.Session) {
	id, ok := s.bookingID(w, r)
	if !ok {
		return
	}
	var body struct {
		Version  *int        `json:"version"`
		KMStart  *odometerIn `json:"km_start"`
		KMEnd    *odometerIn `json:"km_end"`
		Override *string     `json:"km_start_override_reason"`
	}
	if err := decodeJSON(w, r, &body); err != nil {
		s.fail(w, r, err)
		return
	}
	v := &validator{}
	in := booking.CompleteInput{Version: v.version(body.Version)}
	if body.KMStart == nil {
		v.add("km_start", "required")
	} else {
		in.KMStart = booking.Odometer(*body.KMStart)
	}
	if body.KMEnd == nil {
		v.add("km_end", "required")
	} else {
		in.KMEnd = booking.Odometer(*body.KMEnd)
	}
	if body.Override != nil {
		in.KMStartReason = *body.Override
		v.maxLen("km_start_override_reason", in.KMStartReason, maxReason)
	}
	if err := v.err(); err != nil {
		s.fail(w, r, err)
		return
	}
	p := sess.Account.Principal()
	b, err := s.commands.Complete(r.Context(), p, id, in)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.respond(w, r, p, http.StatusOK, b)
}

type vehicleOptionJSON struct {
	Vehicle    vehicleJSON `json:"vehicle"`
	Selectable bool        `json:"selectable"`
	Reasons    []string    `json:"reasons"`
}

type driverOptionJSON struct {
	Driver     userRefJSON `json:"driver"`
	Selectable bool        `json:"selectable"`
	Reasons    []string    `json:"reasons"`
}

func reasonsOut(rs []booking.Reason) []string {
	out := make([]string, len(rs))
	for i, r := range rs {
		out[i] = string(r)
	}
	return out
}

func (s *server) assignmentOptions(w http.ResponseWriter, r *http.Request, sess auth.Session) {
	id, ok := s.bookingID(w, r)
	if !ok {
		return
	}
	o, err := s.queries.AssignmentOptions(r.Context(), sess.Account.Principal(), id)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	out := struct {
		Vehicles []vehicleOptionJSON `json:"vehicles"`
		Drivers  []driverOptionJSON  `json:"drivers"`
	}{make([]vehicleOptionJSON, len(o.Vehicles)), make([]driverOptionJSON, len(o.Drivers))}
	for i, v := range o.Vehicles {
		status := "unavailable"
		if v.Available {
			status = "available"
		}
		out.Vehicles[i] = vehicleOptionJSON{
			Vehicle:    vehicleJSON{ID: v.ID, Plate: v.Plate, VehicleType: v.Type, Seats: v.Seats, Status: status, LastOdometer: odoOut(v.LastOdometer)},
			Selectable: v.Selectable(), Reasons: reasonsOut(v.Reasons),
		}
	}
	for i, d := range o.Drivers {
		out.Drivers[i] = driverOptionJSON{Driver: userRefJSON{ID: d.ID, Name: d.Name}, Selectable: d.Selectable(), Reasons: reasonsOut(d.Reasons)}
	}
	writeJSON(w, http.StatusOK, out)
}

// userRefJSON is openapi UserRef.
type userRefJSON struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type calendarDetailJSON struct {
	BookingNo        string `json:"booking_no"`
	Purpose          string `json:"purpose"`
	RequesterName    string `json:"requester_name"`
	OrganizationName string `json:"organization_name"`
}

// calendarEventJSON: detail is left out (omitempty on a nil pointer) for masked events.
type calendarEventJSON struct {
	BookingID string              `json:"booking_id"`
	StartAt   string              `json:"start_at"`
	EndAt     string              `json:"end_at"`
	Status    string              `json:"status"`
	Masked    bool                `json:"masked"`
	Detail    *calendarDetailJSON `json:"detail,omitempty"`
}

func (s *server) calendarEvents(w http.ResponseWriter, r *http.Request, sess auth.Session) {
	q := r.URL.Query()
	v := &validator{}
	var from, to time.Time
	for field, dst := range map[string]*time.Time{"from": &from, "to": &to} {
		raw := q.Get(field)
		if raw == "" {
			v.add(field, "required")
			continue
		}
		t, err := time.Parse(time.RFC3339, raw)
		if err != nil {
			v.add(field, "must be an RFC 3339 timestamp with a UTC offset")
			continue
		}
		*dst = t
	}
	if err := v.err(); err != nil {
		s.fail(w, r, err)
		return
	}
	events, err := s.queries.Calendar(r.Context(), sess.Account.Principal(), from, to)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	out := make([]calendarEventJSON, len(events))
	for i, e := range events {
		out[i] = calendarEventJSON{
			BookingID: e.BookingID, StartAt: e.StartAt.UTC().Format(time.RFC3339), EndAt: e.EndAt.UTC().Format(time.RFC3339),
			Status: string(e.Status), Masked: e.Masked,
		}
		if e.Detail != nil {
			out[i].Detail = &calendarDetailJSON{BookingNo: e.Detail.BookingNo, Purpose: e.Detail.Purpose, RequesterName: e.Detail.RequesterName, OrganizationName: e.Detail.OrgName}
		}
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *server) dashboard(w http.ResponseWriter, r *http.Request, sess auth.Session) {
	d, err := s.queries.Dashboard(r.Context(), sess.Account.Principal())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, struct {
		Date                string `json:"date"`
		BookingsToday       int    `json:"bookings_today"`
		VehiclesTotal       int    `json:"vehicles_total"`
		VehiclesInUseNow    int    `json:"vehicles_in_use_now"`
		VehiclesUnavailable int    `json:"vehicles_unavailable"`
	}{d.Date, d.BookingsToday, d.VehiclesTotal, d.VehiclesInUseNow, d.VehiclesUnavailable})
}
