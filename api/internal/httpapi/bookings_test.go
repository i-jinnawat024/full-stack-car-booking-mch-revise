package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"

	"carbooking/internal/auth"
	"carbooking/internal/booking"
	"carbooking/internal/platform/apperr"
)

// stubCommands records what the HTTP layer asked the domain to do and answers
// with a canned result. The domain rules themselves are tested in package booking
// and against Postgres; here we pin the request -> call -> response contract.
type stubCommands struct {
	call string // method name of the last call
	p    auth.Principal
	id   string
	ver  int
	note string
	in   any // CreateInput, Changes, *Changes, AssignInput, CompleteInput
	n    int // number of calls

	ret booking.Booking
	err error
}

func (s *stubCommands) rec(name string, p auth.Principal, id string, ver int, note string, in any) (booking.Booking, error) {
	s.call, s.p, s.id, s.ver, s.note, s.in = name, p, id, ver, note, in
	s.n++
	return s.ret, s.err
}
func (s *stubCommands) Create(_ context.Context, p auth.Principal, in booking.CreateInput) (booking.Booking, error) {
	return s.rec("Create", p, "", 0, "", in)
}
func (s *stubCommands) Update(_ context.Context, p auth.Principal, id string, v int, c booking.Changes) (booking.Booking, error) {
	return s.rec("Update", p, id, v, "", c)
}
func (s *stubCommands) Approve(_ context.Context, p auth.Principal, id string, v int, n string) (booking.Booking, error) {
	return s.rec("Approve", p, id, v, n, nil)
}
func (s *stubCommands) Reject(_ context.Context, p auth.Principal, id string, v int, n string) (booking.Booking, error) {
	return s.rec("Reject", p, id, v, n, nil)
}
func (s *stubCommands) FleetReject(_ context.Context, p auth.Principal, id string, v int, n string) (booking.Booking, error) {
	return s.rec("FleetReject", p, id, v, n, nil)
}
func (s *stubCommands) Cancel(_ context.Context, p auth.Principal, id string, v int, n string) (booking.Booking, error) {
	return s.rec("Cancel", p, id, v, n, nil)
}
func (s *stubCommands) Resubmit(_ context.Context, p auth.Principal, id string, v int, c *booking.Changes) (booking.Booking, error) {
	return s.rec("Resubmit", p, id, v, "", c)
}
func (s *stubCommands) Assign(_ context.Context, p auth.Principal, id string, in booking.AssignInput) (booking.Booking, error) {
	return s.rec("Assign", p, id, in.Version, "", in)
}
func (s *stubCommands) Complete(_ context.Context, p auth.Principal, id string, in booking.CompleteInput) (booking.Booking, error) {
	return s.rec("Complete", p, id, in.Version, "", in)
}

type stubQueries struct {
	detail  booking.Detail
	page    booking.Page
	err     error
	gotID   string
	gotP    auth.Principal
	gotList booking.ListQuery
	lists   int
	options booking.AssignmentOptions
	events  []booking.CalendarEvent
	dash    booking.Dashboard
	gotFrom time.Time
	gotTo   time.Time
}

func (q *stubQueries) Get(_ context.Context, p auth.Principal, id string) (booking.Detail, error) {
	q.gotP, q.gotID = p, id
	return q.detail, q.err
}
func (q *stubQueries) List(_ context.Context, p auth.Principal, in booking.ListQuery) (booking.Page, error) {
	q.gotP, q.gotList = p, in
	q.lists++
	return q.page, q.err
}
func (q *stubQueries) AssignmentOptions(_ context.Context, p auth.Principal, id string) (booking.AssignmentOptions, error) {
	q.gotP, q.gotID = p, id
	return q.options, q.err
}
func (q *stubQueries) Calendar(_ context.Context, p auth.Principal, from, to time.Time) ([]booking.CalendarEvent, error) {
	q.gotP, q.gotFrom, q.gotTo = p, from, to
	return q.events, q.err
}
func (q *stubQueries) Dashboard(_ context.Context, p auth.Principal) (booking.Dashboard, error) {
	q.gotP = p
	return q.dash, q.err
}
func (q *stubQueries) Present(_ context.Context, _ auth.Principal, b booking.Booking) (booking.Detail, error) {
	if q.err != nil {
		return booking.Detail{}, q.err
	}
	d := q.detail
	d.Booking = b
	return d, nil
}

const bid = "11111111-2222-3333-4444-555555555555"

type bookingApp struct {
	*app
	cmds *stubCommands
	qs   *stubQueries
	sess loggedIn
}

func newBookingApp(t *testing.T) *bookingApp {
	t.Helper()
	cmds, qs := &stubCommands{}, &stubQueries{}
	a := newApp(t, func(d *Deps) { d.Commands, d.Queries = cmds, qs })
	return &bookingApp{app: a, cmds: cmds, qs: qs, sess: a.login("1001", "correct horse")}
}

func (b *bookingApp) send(method, path, body string) resp {
	return b.do(req{method: method, path: "/api/v1" + path, body: body, cookie: b.sess.token, csrf: b.sess.csrf})
}

var t0 = time.Date(2026, 12, 20, 2, 0, 0, 0, time.UTC)

func sampleBooking() booking.Booking {
	return booking.Booking{
		ID: bid, No: "2026-17", Status: booking.StatusPendingApproval, Version: 3,
		Requester: booking.Requester{ID: "u1", Name: "สมชาย u1", OrgID: "org1", OrgName: "ฝ่ายหนึ่ง", Mobile: "0812345678"},
		Details: booking.Details{
			Purpose: "ประชุม", Origin: "สำนักงาน", Destination: "ศาลากลาง",
			StartAt: t0.In(booking.Bangkok), EndAt: t0.Add(3 * time.Hour).In(booking.Bangkok),
			Passengers: []string{"ก", "ข"},
		},
		CreatedAt: t0.Add(-48 * time.Hour), UpdatedAt: t0.Add(-24 * time.Hour),
	}
}

func decodeMap(t *testing.T, r resp) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(r.Body.Bytes(), &m); err != nil {
		t.Fatalf("not JSON: %v: %s", err, r.Body)
	}
	return m
}

const validCreate = `{"purpose":"ประชุม","origin":"สำนักงาน","destination":"ศาลากลาง",
	"start_at":"2026-12-20T09:00:00+07:00","end_at":"2026-12-20T12:00:00+07:00",
	"passengers":["ก","ข"],"overtime_compensation":{"requested":true,"detail":"ล่วงเวลา 2 ชม."},
	"contact_mobile":"0899999999"}`

func TestCreateBooking(t *testing.T) {
	a := newBookingApp(t)
	a.cmds.ret = sampleBooking()
	res := a.send("POST", "/bookings", validCreate)
	if res.Code != 201 {
		t.Fatalf("%d %s", res.Code, res.Body)
	}
	if loc := res.Header().Get("Location"); loc != "/api/v1/bookings/"+bid {
		t.Errorf("Location = %q", loc)
	}

	in := a.cmds.in.(booking.CreateInput)
	want := booking.CreateInput{
		Details: booking.Details{
			Purpose: "ประชุม", Origin: "สำนักงาน", Destination: "ศาลากลาง",
			StartAt: time.Date(2026, 12, 20, 2, 0, 0, 0, time.UTC), EndAt: time.Date(2026, 12, 20, 5, 0, 0, 0, time.UTC),
			Passengers: []string{"ก", "ข"}, Overtime: booking.Overtime{Requested: true, Detail: "ล่วงเวลา 2 ชม."},
		},
		ContactMobile: "0899999999",
	}
	if !in.StartAt.Equal(want.StartAt) || !in.EndAt.Equal(want.EndAt) {
		t.Errorf("times: %v – %v", in.StartAt, in.EndAt)
	}
	in.StartAt, in.EndAt, want.StartAt, want.EndAt = time.Time{}, time.Time{}, time.Time{}, time.Time{}
	if !reflect.DeepEqual(in, want) {
		t.Errorf("input:\n got %+v\nwant %+v", in, want)
	}
	if p := a.cmds.p; p.UserID != "u1" || p.Role != auth.RoleUser || p.OrgID != "org1" {
		t.Errorf("principal comes from the session, got %+v", p)
	}

	m := decodeMap(t, res)
	if m["id"] != bid || m["booking_no"] != "2026-17" || m["status"] != "pending_approval" || m["version"] != float64(3) ||
		m["passenger_count"] != float64(2) || m["start_at"] != "2026-12-20T02:00:00Z" {
		t.Errorf("body: %s", res.Body)
	}
	req := m["requester"].(map[string]any)
	if req["organization_id"] != "org1" || req["organization_name"] != "ฝ่ายหนึ่ง" || req["mobile"] != "0812345678" {
		t.Errorf("requester: %v", req)
	}
	// optional objects are present as null, lists as [] (the UI iterates them)
	for _, k := range []string{"approval", "assignment", "completion", "km_start_suggested", "last_note"} {
		if v, ok := m[k]; !ok || v != nil {
			t.Errorf("%s = %v, want explicit null", k, v)
		}
	}
	if acts, ok := m["allowed_actions"].([]any); !ok || len(acts) != 0 {
		t.Errorf("allowed_actions = %v", m["allowed_actions"])
	}
	if _, has := m["events"]; has {
		t.Error("command responses carry no events (that is the GET)")
	}
}

func TestCreateBookingInputValidation(t *testing.T) {
	a := newBookingApp(t)
	post := func(body string) resp { return a.send("POST", "/bookings", body) }
	mustFail := func(label string, body string, field string) {
		t.Helper()
		before := a.cmds.n
		p := wantProblem(t, label, post(body), 400, "VALIDATION_FAILED")
		if a.cmds.n != before {
			t.Errorf("%s: the domain was called", label)
		}
		if field != "" {
			found := false
			for _, e := range p.Errors {
				found = found || e.Field == field
			}
			if !found {
				t.Errorf("%s: no error for %q in %+v (detail %q)", label, field, p.Errors, p.Detail)
			}
		}
	}
	valid := func(mut string) string { return strings.Replace(validCreate, mut, "", 1) }

	mustFail("empty object", `{}`, "overtime_compensation")
	mustFail("overtime flag missing", strings.Replace(validCreate, `"requested":true,`, "", 1), "overtime_compensation.requested")
	mustFail("overtime object missing", strings.Replace(validCreate, `"overtime_compensation":{"requested":true,"detail":"ล่วงเวลา 2 ชม."},`, "", 1), "overtime_compensation")
	mustFail("unknown field", strings.Replace(validCreate, `"purpose"`, `"status":"approved","purpose"`, 1), "")
	mustFail("wrong type", strings.Replace(validCreate, `"passengers":["ก","ข"]`, `"passengers":"ก"`, 1), "passengers")
	mustFail("number where string expected", strings.Replace(validCreate, `"purpose":"ประชุม"`, `"purpose":5`, 1), "purpose")
	mustFail("time without offset", strings.Replace(validCreate, `2026-12-20T09:00:00+07:00`, `2026-12-20T09:00:00`, 1), "")
	mustFail("not a time", strings.Replace(validCreate, `2026-12-20T09:00:00+07:00`, `tomorrow`, 1), "")
	_ = valid

	if a.cmds.n != 0 {
		t.Fatal("nothing invalid may reach the domain")
	}

	// missing required values are for the domain's Validate to name (one source of truth)
	a.cmds.err = &booking.ValidationError{Fields: []booking.FieldError{{Field: "purpose", Message: "required"}, {Field: "passengers[1]", Message: "must not be empty"}}}
	p := wantProblem(t, "domain validation", post(validCreate), 400, "VALIDATION_FAILED")
	if len(p.Errors) != 2 || p.Errors[1].Field != "passengers[1]" {
		t.Errorf("errors: %+v", p.Errors)
	}
}

func TestBookingRoutesNeedASessionAndCSRF(t *testing.T) {
	a := newBookingApp(t)
	for _, tc := range []struct{ method, path string }{
		{"GET", "/bookings"}, {"POST", "/bookings"}, {"GET", "/bookings/" + bid}, {"PATCH", "/bookings/" + bid},
		{"POST", "/bookings/" + bid + "/approve"}, {"POST", "/bookings/" + bid + "/reject"},
		{"POST", "/bookings/" + bid + "/fleet-reject"}, {"POST", "/bookings/" + bid + "/resubmit"},
		{"GET", "/bookings/" + bid + "/assignment-options"}, {"GET", "/calendar/events"}, {"GET", "/dashboard"},
		{"POST", "/bookings/" + bid + "/assign"}, {"POST", "/bookings/" + bid + "/cancel"},
		{"POST", "/bookings/" + bid + "/complete"},
	} {
		label := tc.method + " " + tc.path
		wantProblem(t, label+" without a session", a.do(req{method: tc.method, path: "/api/v1" + tc.path, body: `{}`}), 401, "UNAUTHENTICATED")
		if tc.method != "GET" {
			wantProblem(t, label+" without CSRF", a.do(req{method: tc.method, path: "/api/v1" + tc.path, body: `{}`, cookie: a.sess.token}), 403, "CSRF_INVALID")
		}
	}
	if a.cmds.n != 0 || a.qs.lists != 0 {
		t.Error("an unauthenticated request reached the domain")
	}

	forced := a.login("3003", "first password")
	wantProblem(t, "must change password first", a.do(req{method: "GET", path: "/api/v1/bookings", cookie: forced.token}), 403, "PASSWORD_CHANGE_REQUIRED")
	wantProblem(t, "must change password first (write)", a.do(forced.post("/api/v1/bookings", validCreate)), 403, "PASSWORD_CHANGE_REQUIRED")
	if a.cmds.n != 0 {
		t.Error("a user who must change their password reached the domain")
	}
}

func TestBookingRoutesAbsentWithoutServices(t *testing.T) {
	a := newApp(t) // auth only
	s := a.login("1001", "correct horse")
	res := a.do(req{method: "GET", path: "/api/v1/bookings", cookie: s.token})
	if res.Code != http.StatusNotFound {
		t.Errorf("%d", res.Code)
	}
}

func TestMalformedBookingIDIsNotFound(t *testing.T) {
	a := newBookingApp(t)
	for _, id := range []string{"nope", "1", "11111111-2222-3333-4444-55555555555", "11111111-2222-3333-4444-5555555555zz", "%27%20OR%201=1"} {
		wantProblem(t, "GET "+id, a.send("GET", "/bookings/"+id, ""), 404, "NOT_FOUND")
		wantProblem(t, "POST "+id, a.send("POST", "/bookings/"+id+"/approve", `{"version":1}`), 404, "NOT_FOUND")
		wantProblem(t, "options "+id, a.send("GET", "/bookings/"+id+"/assignment-options", ""), 404, "NOT_FOUND")
	}
	if a.cmds.n != 0 || a.qs.gotID != "" {
		t.Error("a malformed id reached the domain")
	}
}

func TestUpdateBooking(t *testing.T) {
	a := newBookingApp(t)
	a.cmds.ret = sampleBooking()

	res := a.send("PATCH", "/bookings/"+bid, `{"version":3,"changes":{"purpose":"ใหม่","passengers":["ค"],"overtime_compensation":{"requested":false}}}`)
	if res.Code != 200 {
		t.Fatalf("%d %s", res.Code, res.Body)
	}
	c := a.cmds.in.(booking.Changes)
	if a.cmds.call != "Update" || a.cmds.id != bid || a.cmds.ver != 3 {
		t.Errorf("call %s id %s version %d", a.cmds.call, a.cmds.id, a.cmds.ver)
	}
	if c.Purpose == nil || *c.Purpose != "ใหม่" || c.Passengers == nil || !reflect.DeepEqual(*c.Passengers, []string{"ค"}) ||
		c.Overtime == nil || c.Overtime.Requested {
		t.Errorf("changes: %+v", c)
	}
	// absent fields stay nil: "not provided" must never become "set to empty"
	if c.Origin != nil || c.Destination != nil || c.StartAt != nil || c.EndAt != nil || c.ContactMobile != nil {
		t.Errorf("absent fields were set: %+v", c)
	}

	wantProblem(t, "no version", a.send("PATCH", "/bookings/"+bid, `{"changes":{"purpose":"x"}}`), 400, "VALIDATION_FAILED")
	wantProblem(t, "version 0", a.send("PATCH", "/bookings/"+bid, `{"version":0,"changes":{"purpose":"x"}}`), 400, "VALIDATION_FAILED")
	wantProblem(t, "version as string", a.send("PATCH", "/bookings/"+bid, `{"version":"3","changes":{"purpose":"x"}}`), 400, "VALIDATION_FAILED")
	wantProblem(t, "no changes object", a.send("PATCH", "/bookings/"+bid, `{"version":3}`), 400, "VALIDATION_FAILED")
	p := wantProblem(t, "overtime without flag", a.send("PATCH", "/bookings/"+bid, `{"version":3,"changes":{"overtime_compensation":{"detail":"x"}}}`), 400, "VALIDATION_FAILED")
	if len(p.Errors) != 1 || p.Errors[0].Field != "overtime_compensation.requested" {
		t.Errorf("errors: %+v", p.Errors)
	}
	n := a.cmds.n
	a.cmds.err = &booking.ValidationError{Fields: []booking.FieldError{{Field: "changes", Message: "nothing to change"}}}
	wantProblem(t, "empty changes object (domain decides)", a.send("PATCH", "/bookings/"+bid, `{"version":3,"changes":{}}`), 400, "VALIDATION_FAILED")
	if a.cmds.n != n+1 {
		t.Error("empty changes must be judged by the domain")
	}
}

func TestNoteCommands(t *testing.T) {
	a := newBookingApp(t)
	a.cmds.ret = sampleBooking()
	for _, tc := range []struct {
		path, call   string
		noteRequired bool
	}{
		{"approve", "Approve", false}, {"reject", "Reject", true},
		{"fleet-reject", "FleetReject", true}, {"cancel", "Cancel", false},
	} {
		path := "/bookings/" + bid + "/" + tc.path
		res := a.send("POST", path, `{"version":4,"note":"  เหตุผล  "}`)
		if res.Code != 200 || a.cmds.call != tc.call || a.cmds.id != bid || a.cmds.ver != 4 || a.cmds.note != "  เหตุผล  " {
			t.Errorf("%s: %d call=%s id=%s ver=%d note=%q", tc.path, res.Code, a.cmds.call, a.cmds.id, a.cmds.ver, a.cmds.note)
		}
		n := a.cmds.n
		wantProblem(t, tc.path+": no version", a.send("POST", path, `{"note":"x"}`), 400, "VALIDATION_FAILED")
		wantProblem(t, tc.path+": negative version", a.send("POST", path, `{"version":-1,"note":"x"}`), 400, "VALIDATION_FAILED")
		wantProblem(t, tc.path+": note too long", a.send("POST", path, `{"version":4,"note":"`+strings.Repeat("ก", maxNote+1)+`"}`), 400, "VALIDATION_FAILED")
		if res := a.send("POST", path, `{"version":4,"note":"`+strings.Repeat("ก", maxNote)+`"}`); res.Code != 200 {
			t.Errorf("%s: a note of exactly %d characters was refused", tc.path, maxNote)
		}
		n += 1 // the max-length call above
		for _, body := range []string{`{"version":4}`, `{"version":4,"note":null}`, `{"version":4,"note":"   "}`} {
			res := a.send("POST", path, body)
			if tc.noteRequired {
				wantProblem(t, tc.path+": missing note "+body, res, 400, "VALIDATION_FAILED")
			} else if res.Code != 200 {
				t.Errorf("%s: optional note refused for %s: %d", tc.path, body, res.Code)
			} else {
				n++
			}
		}
		if a.cmds.n != n {
			t.Errorf("%s: %d domain calls, want %d (invalid requests must not reach it)", tc.path, a.cmds.n, n)
		}
		a.cmds.n = 0
	}
	wantProblem(t, "extra field", a.send("POST", "/bookings/"+bid+"/approve", `{"version":1,"status":"assigned"}`), 400, "VALIDATION_FAILED")
}

func TestResubmit(t *testing.T) {
	a := newBookingApp(t)
	a.cmds.ret = sampleBooking()
	if res := a.send("POST", "/bookings/"+bid+"/resubmit", `{"version":2}`); res.Code != 200 {
		t.Fatalf("%d %s", res.Code, res.Body)
	}
	if c := a.cmds.in.(*booking.Changes); c != nil {
		t.Errorf("no changes given, domain got %+v", c)
	}
	if res := a.send("POST", "/bookings/"+bid+"/resubmit", `{"version":2,"changes":{"origin":"ที่ใหม่"}}`); res.Code != 200 {
		t.Fatalf("%d %s", res.Code, res.Body)
	}
	c := a.cmds.in.(*booking.Changes)
	if c == nil || c.Origin == nil || *c.Origin != "ที่ใหม่" || c.Purpose != nil {
		t.Errorf("changes: %+v", c)
	}
	wantProblem(t, "no version", a.send("POST", "/bookings/"+bid+"/resubmit", `{}`), 400, "VALIDATION_FAILED")
	wantProblem(t, "bad changes", a.send("POST", "/bookings/"+bid+"/resubmit", `{"version":2,"changes":{"overtime_compensation":{}}}`), 400, "VALIDATION_FAILED")
}

func TestAssign(t *testing.T) {
	a := newBookingApp(t)
	a.cmds.ret = sampleBooking()
	veh, drv := "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa", "bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb"
	res := a.send("POST", "/bookings/"+bid+"/assign", `{"version":5,"vehicle_id":"`+veh+`","driver_id":"`+drv+`"}`)
	if res.Code != 200 || a.cmds.in.(booking.AssignInput) != (booking.AssignInput{Version: 5, VehicleID: veh, DriverID: drv}) {
		t.Errorf("%d %+v", res.Code, a.cmds.in)
	}
	n := a.cmds.n
	p := wantProblem(t, "bad ids", a.send("POST", "/bookings/"+bid+"/assign", `{"version":5,"vehicle_id":"v1","driver_id":""}`), 400, "VALIDATION_FAILED")
	if len(p.Errors) != 2 || p.Errors[0].Field != "vehicle_id" || p.Errors[1].Field != "driver_id" {
		t.Errorf("errors: %+v", p.Errors)
	}
	wantProblem(t, "nothing", a.send("POST", "/bookings/"+bid+"/assign", `{}`), 400, "VALIDATION_FAILED")
	if a.cmds.n != n {
		t.Error("invalid assign reached the domain")
	}

	// who is in the way comes back in `conflicts`
	a.cmds.err = &booking.ResourceConflictError{Conflicts: []booking.Conflict{
		{Resource: "vehicle", BookingID: "other", BookingNo: "2026-9", StartAt: t0.In(booking.Bangkok), EndAt: t0.Add(time.Hour)},
	}}
	res = a.send("POST", "/bookings/"+bid+"/assign", `{"version":5,"vehicle_id":"`+veh+`","driver_id":"`+drv+`"}`)
	wantProblem(t, "overlap", res, 409, "RESOURCE_CONFLICT")
	cs := decodeMap(t, res)["conflicts"].([]any)
	c := cs[0].(map[string]any)
	if len(cs) != 1 || c["resource"] != "vehicle" || c["booking_id"] != "other" || c["booking_no"] != "2026-9" || c["start_at"] != "2026-12-20T02:00:00Z" {
		t.Errorf("conflicts: %v", cs)
	}
	a.cmds.err = booking.ErrResourceConflict
	res = a.send("POST", "/bookings/"+bid+"/assign", `{"version":5,"vehicle_id":"`+veh+`","driver_id":"`+drv+`"}`)
	wantProblem(t, "overlap without details", res, 409, "RESOURCE_CONFLICT")
	if _, has := decodeMap(t, res)["conflicts"]; has {
		t.Error("empty conflicts list must be omitted")
	}
}

func TestComplete(t *testing.T) {
	a := newBookingApp(t)
	a.cmds.ret = sampleBooking()
	path := "/bookings/" + bid + "/complete"
	for _, tc := range []struct {
		body       string
		start, end booking.Odometer
	}{
		{`{"version":2,"km_start":12,"km_end":30}`, 12_00, 30_00},
		{`{"version":2,"km_start":12.5,"km_end":30.25}`, 12_50, 30_25},
		{`{"version":2,"km_start":0.07,"km_end":0.1}`, 7, 10}, // float64 would give 7.000000000000001
		{`{"version":2,"km_start":1234.56,"km_end":99999999.99}`, 1234_56, 99999999_99},
		{`{"version":2,"km_start":-5,"km_end":3}`, -5_00, 3_00}, // the domain rejects negatives, with its own message
	} {
		res := a.send("POST", path, tc.body)
		in, _ := a.cmds.in.(booking.CompleteInput)
		if res.Code != 200 || in.KMStart != tc.start || in.KMEnd != tc.end {
			t.Errorf("%s: %d start=%d end=%d", tc.body, res.Code, in.KMStart, in.KMEnd)
		}
	}
	res := a.send("POST", path, `{"version":2,"km_start":1,"km_end":2,"km_start_override_reason":"มิเตอร์เสีย"}`)
	if in := a.cmds.in.(booking.CompleteInput); res.Code != 200 || in.KMStartReason != "มิเตอร์เสีย" || in.Version != 2 {
		t.Errorf("reason: %d %+v", res.Code, in)
	}

	n := a.cmds.n
	for label, body := range map[string]string{
		"string odometer":        `{"version":2,"km_start":"12","km_end":30}`,
		"three decimals":         `{"version":2,"km_start":12.345,"km_end":30}`,
		"exponent":               `{"version":2,"km_start":1e3,"km_end":2e3}`,
		"too many digits":        `{"version":2,"km_start":123456789,"km_end":999999999}`,
		"null start":             `{"version":2,"km_start":null,"km_end":30}`,
		"missing end":            `{"version":2,"km_start":12}`,
		"missing both":           `{"version":2}`,
		"no version":             `{"km_start":1,"km_end":2}`,
		"reason too long":        `{"version":2,"km_start":1,"km_end":2,"km_start_override_reason":"` + strings.Repeat("ก", maxReason+1) + `"}`,
		"boolean":                `{"version":2,"km_start":true,"km_end":2}`,
		"leading plus (invalid)": `{"version":2,"km_start":+1,"km_end":2}`,
	} {
		wantProblem(t, label, a.send("POST", path, body), 400, "VALIDATION_FAILED")
	}
	if a.cmds.n != n {
		t.Error("invalid complete reached the domain")
	}

	a.cmds.err = booking.ErrKMStartReasonRequired
	wantProblem(t, "reason required (domain)", a.send("POST", path, `{"version":2,"km_start":1,"km_end":2}`), 422, "KM_START_REASON_REQUIRED")
}

func TestOdometerOutputIsExactDecimal(t *testing.T) {
	for in, want := range map[booking.Odometer]string{0: "0.00", 5: "0.05", 1230: "12.30", 1_000_00: "1000.00", 12345_67: "12345.67", -250: "-2.50"} {
		if got := string(odoOut(in)); got != want {
			t.Errorf("odoOut(%d) = %s, want %s", in, got, want)
		}
	}
}

func TestCommandErrorsKeepTheirStatus(t *testing.T) {
	a := newBookingApp(t)
	for _, tc := range []struct {
		err    error
		status int
		code   string
	}{
		{booking.ErrNotFound, 404, "NOT_FOUND"},
		{booking.ErrForbidden, 403, "FORBIDDEN"},
		{booking.ErrVersionConflict, 409, "VERSION_CONFLICT"},
		{booking.ErrIllegalTransition, 409, "ILLEGAL_TRANSITION"},
		{booking.ErrSelfApproval, 422, "SELF_APPROVAL"},
		{errors.New("pq: password authentication failed for user carbooking"), 500, "INTERNAL"},
	} {
		a.cmds.err = tc.err
		res := a.send("POST", "/bookings/"+bid+"/approve", `{"version":1}`)
		p := wantProblem(t, tc.code, res, tc.status, tc.code)
		if tc.status == 500 && strings.Contains(res.Body.String(), "password authentication") {
			t.Errorf("internal error text leaked to the client: %s", res.Body)
		}
		_ = p
	}
}

func TestGetBookingDetail(t *testing.T) {
	a := newBookingApp(t)
	b := sampleBooking()
	b.Status = booking.StatusAssigned
	b.ApproverID, b.ApproverName, b.ApprovedAt = "ap1", "หัวหน้า", t0.Add(-time.Hour)
	b.Assignment = &booking.Assignment{VehicleID: "v1", VehiclePlate: "1กก 1234", DriverID: "d1", DriverName: "คนขับ", DriverMobile: "0811111111", FleetAdminID: "adm", FleetAdminName: "แอดมิน", AssignedAt: t0.Add(-30 * time.Minute)}
	odo := booking.Odometer(1234_50)
	a.qs.detail = booking.Detail{
		View:             booking.View{Booking: b, AllowedActions: []booking.Action{booking.ActionComplete, booking.ActionAssign}},
		KMStartSuggested: &odo,
		LastNote:         "เหตุผลล่าสุด",
		Events: []booking.Event{
			{ID: 1, Type: booking.EventSubmitted, To: booking.StatusPendingApproval, ActorName: "สมชาย", At: t0.Add(-5 * time.Hour)},
			{ID: 2, Type: booking.EventApproved, From: booking.StatusPendingApproval, To: booking.StatusApproved, ActorName: "หัวหน้า", Note: "ok", At: t0.Add(-time.Hour)},
		},
	}
	res := a.send("GET", "/bookings/"+bid, "")
	if res.Code != 200 || a.qs.gotID != bid || a.qs.gotP.UserID != "u1" {
		t.Fatalf("%d %s (id %q, p %+v)", res.Code, res.Body, a.qs.gotID, a.qs.gotP)
	}
	m := decodeMap(t, res)
	if m["km_start_suggested"] != 1234.5 || m["last_note"] != "เหตุผลล่าสุด" || m["status"] != "assigned" {
		t.Errorf("derived fields: %s", res.Body)
	}
	if !strings.Contains(res.Body.String(), `"km_start_suggested":1234.50`) {
		t.Errorf("odometer must keep two decimals: %s", res.Body)
	}
	if !reflect.DeepEqual(m["allowed_actions"], []any{"complete", "assign"}) {
		t.Errorf("allowed_actions: %v", m["allowed_actions"])
	}
	ap := m["approval"].(map[string]any)
	asg := m["assignment"].(map[string]any)
	if ap["approver_name"] != "หัวหน้า" || ap["approver_id"] != "ap1" || ap["approved_at"] != "2026-12-20T01:00:00Z" ||
		asg["vehicle_plate"] != "1กก 1234" || asg["driver_name"] != "คนขับ" || asg["driver_mobile"] != "0811111111" || asg["fleet_admin_name"] != "แอดมิน" || m["completion"] != nil {
		t.Errorf("approval/assignment: %v %v", ap, asg)
	}
	ev := m["events"].([]any)
	e0, e1 := ev[0].(map[string]any), ev[1].(map[string]any)
	if len(ev) != 2 || e0["from_status"] != nil || e0["note"] != nil || e0["event_type"] != "submitted" || e0["id"] != float64(1) ||
		e1["from_status"] != "pending_approval" || e1["to_status"] != "approved" || e1["note"] != "ok" || e1["actor_name"] != "หัวหน้า" {
		t.Errorf("events: %v", ev)
	}

	// completion block
	b.Status, b.Assignment.VehicleID = booking.StatusCompleted, "v1"
	b.Completion = &booking.Completion{KMStart: 100_00, KMEnd: 112_50, KMStartReason: "มิเตอร์เสีย", CompletedAt: t0}
	a.qs.detail = booking.Detail{View: booking.View{Booking: b}}
	m = decodeMap(t, a.send("GET", "/bookings/"+bid, ""))
	c := m["completion"].(map[string]any)
	if c["km_start"] != 100.0 || c["km_end"] != 112.5 || c["total_km"] != 12.5 || c["km_start_override_reason"] != "มิเตอร์เสีย" || m["km_start_suggested"] != nil {
		t.Errorf("completion: %v", c)
	}
	if ev := m["events"].([]any); len(ev) != 0 {
		t.Errorf("events must be [] not null: %v", m["events"])
	}

	a.qs.err = booking.ErrNotFound
	wantProblem(t, "not visible", a.send("GET", "/bookings/"+bid, ""), 404, "NOT_FOUND")
}

func TestListBookings(t *testing.T) {
	a := newBookingApp(t)
	b := sampleBooking()
	b.Status = booking.StatusAssigned
	b.Assignment = &booking.Assignment{VehiclePlate: "1กก 1234", DriverName: "คนขับ"}
	plain := sampleBooking()
	plain.ID = "other"
	a.qs.page = booking.Page{
		Items: []booking.View{{Booking: b, AllowedActions: []booking.Action{booking.ActionCancel}}, {Booking: plain}},
		Page:  2, PageSize: 5, Total: 7,
		StatusCounts: map[booking.Status]int{booking.StatusAssigned: 1, booking.StatusPendingApproval: 6},
	}
	res := a.send("GET", "/bookings?page=2&page_size=5&q=%E0%B8%9B%E0%B8%A3%E0%B8%B0&status=assigned&status=approved&sort=start_asc"+
		"&organization_id=aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa&start_from=2026-12-01T00:00:00%2B07:00&start_to=2026-12-31T00:00:00Z", "")
	if res.Code != 200 {
		t.Fatalf("%d %s", res.Code, res.Body)
	}
	q := a.qs.gotList
	if q.Page != 2 || q.PageSize != 5 || q.Search != "ประ" || q.Sort != booking.SortStartAsc ||
		!reflect.DeepEqual(q.Statuses, []booking.Status{booking.StatusAssigned, booking.StatusApproved}) ||
		q.OrgID != "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa" ||
		!q.StartFrom.Equal(time.Date(2026, 11, 30, 17, 0, 0, 0, time.UTC)) || !q.StartTo.Equal(time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("query: %+v", q)
	}
	if a.qs.gotP.UserID != "u1" || a.qs.gotP.Role != auth.RoleUser {
		t.Errorf("principal: %+v", a.qs.gotP)
	}

	m := decodeMap(t, res)
	if m["page"] != float64(2) || m["page_size"] != float64(5) || m["total"] != float64(7) {
		t.Errorf("paging: %s", res.Body)
	}
	counts := m["status_counts"].(map[string]any)
	if counts["assigned"] != float64(1) || counts["pending_approval"] != float64(6) {
		t.Errorf("status_counts: %v", counts)
	}
	items := m["items"].([]any)
	first, second := items[0].(map[string]any), items[1].(map[string]any)
	if first["vehicle_plate"] != "1กก 1234" || first["driver_name"] != "คนขับ" || first["requester_name"] != "สมชาย u1" ||
		first["requester_organization_name"] != "ฝ่ายหนึ่ง" || first["passenger_count"] != float64(2) || first["purpose"] != "ประชุม" ||
		!reflect.DeepEqual(first["allowed_actions"], []any{"cancel"}) {
		t.Errorf("first item: %v", first)
	}
	if second["vehicle_plate"] != nil || second["driver_name"] != nil || !reflect.DeepEqual(second["allowed_actions"], []any{}) {
		t.Errorf("second item: %v", second)
	}
	if _, has := first["passengers"]; has {
		t.Error("summaries do not carry the passenger list")
	}

	// no parameters: defaults are the domain's to apply
	a.qs.gotList = booking.ListQuery{Page: 99}
	a.qs.page = booking.Page{}
	res = a.send("GET", "/bookings", "")
	if res.Code != 200 || !reflect.DeepEqual(a.qs.gotList, booking.ListQuery{}) {
		t.Errorf("no params: %d %+v", res.Code, a.qs.gotList)
	}
	m = decodeMap(t, res)
	if items, ok := m["items"].([]any); !ok || len(items) != 0 {
		t.Errorf("an empty page must have items: [] — %s", res.Body)
	}
}

func TestListBookingsRejectsBadParameters(t *testing.T) {
	a := newBookingApp(t)
	before := a.qs.lists
	p := wantProblem(t, "all bad", a.send("GET", "/bookings?page=x&page_size=1.5&organization_id=nope&start_from=yesterday&start_to=2026-12-01", ""), 400, "VALIDATION_FAILED")
	got := map[string]bool{}
	for _, e := range p.Errors {
		got[e.Field] = true
	}
	for _, f := range []string{"page", "page_size", "organization_id", "start_from", "start_to"} {
		if !got[f] {
			t.Errorf("no error for %s: %+v", f, p.Errors)
		}
	}
	if a.qs.lists != before {
		t.Error("an invalid query reached the domain")
	}

	// the domain's own validation (unknown status, sort, ranges) is passed through as 400
	a.qs.err = &booking.ValidationError{Fields: []booking.FieldError{{Field: "sort", Message: "must be priority, newest or start_asc"}}}
	wantProblem(t, "domain rejects the sort", a.send("GET", "/bookings?sort=random", ""), 400, "VALIDATION_FAILED")
}

func TestAssignmentOptionsEndpoint(t *testing.T) {
	a := newBookingApp(t)
	a.qs.options = booking.AssignmentOptions{
		Vehicles: []booking.VehicleOption{
			{CandidateVehicle: booking.CandidateVehicle{ID: "v1", Plate: "1กก 1", Type: "รถตู้", Seats: 9, Available: true, LastOdometer: 12345_60}, Reasons: []booking.Reason{}},
			{CandidateVehicle: booking.CandidateVehicle{ID: "v2", Plate: "2ขข 2", Type: "รถเก๋ง", Seats: 2}, Reasons: []booking.Reason{booking.ReasonUnavailable, booking.ReasonSeatsTooFew}},
		},
		Drivers: []booking.DriverOption{
			{CandidateDriver: booking.CandidateDriver{ID: "d1", Name: "สมชาย ใจดี"}, Reasons: []booking.Reason{}},
			{CandidateDriver: booking.CandidateDriver{ID: "d2", Name: "สมศรี", Busy: true}, Reasons: []booking.Reason{booking.ReasonTimeConflict}},
		},
	}
	res := a.send("GET", "/bookings/"+bid+"/assignment-options", "")
	if res.Code != 200 || a.qs.gotID != bid || a.qs.gotP.UserID != "u1" {
		t.Fatalf("%d %s (id %q, p %+v)", res.Code, res.Body, a.qs.gotID, a.qs.gotP)
	}
	m := decodeMap(t, res)
	vs, ds := m["vehicles"].([]any), m["drivers"].([]any)
	v0, v1 := vs[0].(map[string]any), vs[1].(map[string]any)
	veh0 := v0["vehicle"].(map[string]any)
	if len(vs) != 2 || v0["selectable"] != true || len(v0["reasons"].([]any)) != 0 || veh0["id"] != "v1" || veh0["vehicle_type"] != "รถตู้" ||
		veh0["status"] != "available" || veh0["seats"] != float64(9) || !strings.Contains(res.Body.String(), `"last_odometer":12345.60`) {
		t.Errorf("vehicle 0: %s", res.Body)
	}
	if v1["selectable"] != false || !reflect.DeepEqual(v1["reasons"], []any{"UNAVAILABLE", "SEATS_TOO_FEW"}) || v1["vehicle"].(map[string]any)["status"] != "unavailable" {
		t.Errorf("vehicle 1: %v", v1)
	}
	d0, d1 := ds[0].(map[string]any), ds[1].(map[string]any)
	if d0["selectable"] != true || d0["driver"].(map[string]any)["name"] != "สมชาย ใจดี" || d0["driver"].(map[string]any)["id"] != "d1" ||
		d1["selectable"] != false || !reflect.DeepEqual(d1["reasons"], []any{"TIME_CONFLICT"}) {
		t.Errorf("drivers: %v", ds)
	}

	// empty lists are [] not null
	a.qs.options = booking.AssignmentOptions{}
	if res := a.send("GET", "/bookings/"+bid+"/assignment-options", ""); strings.TrimSpace(res.Body.String()) != `{"vehicles":[],"drivers":[]}` {
		t.Errorf("empty: %s", res.Body)
	}
	for _, tc := range []struct {
		err    error
		status int
		code   string
	}{{booking.ErrForbidden, 403, "FORBIDDEN"}, {booking.ErrNotFound, 404, "NOT_FOUND"}, {booking.ErrIllegalTransition, 409, "ILLEGAL_TRANSITION"}} {
		a.qs.err = tc.err
		wantProblem(t, tc.code, a.send("GET", "/bookings/"+bid+"/assignment-options", ""), tc.status, tc.code)
	}
}

func TestCalendarEndpoint(t *testing.T) {
	a := newBookingApp(t)
	start := time.Date(2026, 12, 20, 9, 0, 0, 0, booking.Bangkok)
	a.qs.events = []booking.CalendarEvent{
		{BookingID: "b1", StartAt: start, EndAt: start.Add(time.Hour), Status: booking.StatusAssigned, Masked: true},
		{BookingID: "b2", StartAt: start.Add(2 * time.Hour), EndAt: start.Add(3 * time.Hour), Status: booking.StatusApproved,
			Detail: &booking.CalendarDetail{BookingNo: "2026-7", Purpose: "ประชุม", RequesterName: "สมชาย", OrgName: "ฝ่ายหนึ่ง"}},
	}
	res := a.send("GET", "/calendar/events?from=2026-12-01T00:00:00%2B07:00&to=2026-12-31T00:00:00Z", "")
	if res.Code != 200 {
		t.Fatalf("%d %s", res.Code, res.Body)
	}
	if !a.qs.gotFrom.Equal(time.Date(2026, 11, 30, 17, 0, 0, 0, time.UTC)) || !a.qs.gotTo.Equal(time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC)) || a.qs.gotP.UserID != "u1" {
		t.Errorf("params: %v %v %+v", a.qs.gotFrom, a.qs.gotTo, a.qs.gotP)
	}
	var evs []map[string]any
	if err := json.Unmarshal(res.Body.Bytes(), &evs); err != nil || len(evs) != 2 {
		t.Fatalf("%v %s", err, res.Body)
	}
	e0, e1 := evs[0], evs[1]
	if e0["booking_id"] != "b1" || e0["start_at"] != "2026-12-20T02:00:00Z" || e0["end_at"] != "2026-12-20T03:00:00Z" ||
		e0["status"] != "assigned" || e0["masked"] != true {
		t.Errorf("masked event: %v", e0)
	}
	if _, has := e0["detail"]; has {
		t.Errorf("a masked event must not carry a detail key at all: %v", e0)
	}
	d, _ := e1["detail"].(map[string]any)
	if e1["masked"] != false || d["booking_no"] != "2026-7" || d["purpose"] != "ประชุม" || d["requester_name"] != "สมชาย" || d["organization_name"] != "ฝ่ายหนึ่ง" || len(d) != 4 {
		t.Errorf("detailed event: %v", e1)
	}
	for _, leak := range []string{"mobile", "passengers", "origin", "destination", "version"} {
		if strings.Contains(res.Body.String(), leak) {
			t.Errorf("calendar payload contains %q: %s", leak, res.Body)
		}
	}

	a.qs.events = nil
	if res := a.send("GET", "/calendar/events?from=2026-12-01T00:00:00Z&to=2026-12-02T00:00:00Z", ""); strings.TrimSpace(res.Body.String()) != "[]" {
		t.Errorf("empty must be []: %s", res.Body)
	}

	// parameters are validated before the domain is asked
	a.qs.gotFrom, a.qs.gotTo = time.Time{}, time.Time{}
	for label, qs := range map[string]string{
		"none":         "",
		"no to":        "?from=2026-12-01T00:00:00Z",
		"no from":      "?to=2026-12-01T00:00:00Z",
		"no offset":    "?from=2026-12-01T00:00:00&to=2026-12-02T00:00:00Z",
		"date only":    "?from=2026-12-01&to=2026-12-02",
		"mangled plus": "?from=2026-12-01T00:00:00+07:00&to=2026-12-02T00:00:00Z",
		"garbage":      "?from=x&to=y",
	} {
		p := wantProblem(t, label, a.send("GET", "/calendar/events"+qs, ""), 400, "VALIDATION_FAILED")
		if len(p.Errors) == 0 {
			t.Errorf("%s: no field errors", label)
		}
		if strings.HasPrefix(label, "no ") && label != "no offset" && (len(p.Errors) != 1 || p.Errors[0].Message != "required") {
			t.Errorf("%s: a missing parameter must say \"required\": %+v", label, p.Errors)
		}
	}
	p := wantProblem(t, "both bad", a.send("GET", "/calendar/events?from=x&to=y", ""), 400, "VALIDATION_FAILED")
	if len(p.Errors) != 2 {
		t.Errorf("both fields must be reported: %+v", p.Errors)
	}
	if !a.qs.gotFrom.IsZero() {
		t.Error("an invalid request reached the domain")
	}
	// a domain validation error (bad range) comes out as the same problem
	a.qs.err = apperr.Invalid("to", "must be after from")
	wantProblem(t, "domain range error", a.send("GET", "/calendar/events?from=2026-12-02T00:00:00Z&to=2026-12-01T00:00:00Z", ""), 400, "VALIDATION_FAILED")
}

func TestDashboardEndpoint(t *testing.T) {
	a := newBookingApp(t)
	a.qs.dash = booking.Dashboard{Date: "2026-12-14", DashboardCounts: booking.DashboardCounts{BookingsToday: 4, VehiclesTotal: 9, VehiclesInUseNow: 2, VehiclesUnavailable: 1}}
	res := a.send("GET", "/dashboard", "")
	if res.Code != 200 || a.qs.gotP.UserID != "u1" {
		t.Fatalf("%d %s", res.Code, res.Body)
	}
	m := decodeMap(t, res)
	want := map[string]any{"date": "2026-12-14", "bookings_today": 4.0, "vehicles_total": 9.0, "vehicles_in_use_now": 2.0, "vehicles_unavailable": 1.0}
	if !reflect.DeepEqual(m, want) {
		t.Errorf("body %v, want %v", m, want)
	}
	// zero values are still sent
	a.qs.dash = booking.Dashboard{Date: "2026-12-15"}
	if m := decodeMap(t, a.send("GET", "/dashboard", "")); m["bookings_today"] != 0.0 || m["vehicles_total"] != 0.0 || len(m) != 5 {
		t.Errorf("zeros: %v", m)
	}
	a.qs.err = booking.ErrForbidden
	wantProblem(t, "not admin", a.send("GET", "/dashboard", ""), 403, "FORBIDDEN")
}
