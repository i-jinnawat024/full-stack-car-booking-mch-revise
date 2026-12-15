package store

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"carbooking/internal/auth"
	"carbooking/internal/httpapi"
	"carbooking/internal/platform/clock"
)

// The whole stack over real Postgres: HTTP -> auth -> booking service -> SQL.
// Each layer has its own tests; this one proves they are wired together the way
// the API contract says, using only what a client could do.

type client struct {
	t     *testing.T
	h     http.Handler
	token string
	csrf  string
}

type reply struct {
	status  int
	body    map[string]any
	raw     string
	session string // value of the session cookie set by the response, if any
}

func (c *client) call(method, path, body string) reply {
	c.t.Helper()
	r := httptest.NewRequest(method, "/api/v1"+path, strings.NewReader(body))
	if body != "" {
		r.Header.Set("Content-Type", "application/json")
	}
	if c.token != "" {
		r.AddCookie(&http.Cookie{Name: "session", Value: c.token})
		r.Header.Set("X-CSRF-Token", c.csrf)
	}
	w := httptest.NewRecorder()
	c.h.ServeHTTP(w, r)
	rep := reply{status: w.Code, raw: w.Body.String()}
	for _, ck := range w.Result().Cookies() {
		if ck.Name == "session" {
			rep.session = ck.Value
		}
	}
	_ = json.Unmarshal(w.Body.Bytes(), &rep.body)
	return rep
}

func (r reply) str(k string) string { s, _ := r.body[k].(string); return s }
func (r reply) code() string        { return r.str("code") }
func (r reply) version() int        { v, _ := r.body["version"].(float64); return int(v) }
func (r reply) obj(k string) map[string]any {
	m, _ := r.body[k].(map[string]any)
	return m
}
func (r reply) actions() []string {
	var out []string
	for _, a := range r.body["allowed_actions"].([]any) {
		out = append(out, a.(string))
	}
	return out
}

func (c *client) expect(label string, r reply, status int, code string) reply {
	c.t.Helper()
	if r.status != status || (code != "" && r.code() != code) {
		c.t.Fatalf("%s: got %d %q, want %d %q\n%s", label, r.status, r.code(), status, code, r.raw)
	}
	return r
}

func TestBookingLifecycleOverHTTP(t *testing.T) {
	f := setup(t)
	hash, _ := fastHasher.Hash("correct horse")
	if _, err := f.pool.Exec(ctx, `UPDATE users SET password_hash = $1, must_change_password = false`, hash); err != nil {
		t.Fatal(err)
	}
	authSvc := auth.NewService(f.store, fastHasher, clock.System{}, auth.Options{SessionTTL: time.Hour})
	h := httpapi.NewHandler(httpapi.Deps{
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), DB: f.pool, Auth: authSvc,
		Commands: f.svc, Queries: f.queries(),
	})
	login := func(emp string) *client {
		t.Helper()
		c := &client{t: t, h: h}
		r := c.call("POST", "/auth/login", `{"employee_id":"`+emp+`","password":"correct horse"}`)
		c.expect("login "+emp, r, 200, "")
		c.token, c.csrf = r.session, r.str("csrf_token")
		return c
	}
	user, approver, admin := login("e1"), login("e2"), login("e4")
	stranger, approverOrg2 := login("e7"), login("e8")

	times := func(hours int) string {
		d := slot(hours)
		return `"start_at":"` + d.StartAt.Format(time.RFC3339) + `","end_at":"` + d.EndAt.Format(time.RFC3339) + `"`
	}
	create := func(c *client, hours int, purpose string) reply {
		return c.call("POST", "/bookings", `{"purpose":"`+purpose+`","origin":"สำนักงาน","destination":"กรุงเทพ",`+times(hours)+
			`,"passengers":["สมชาย","สมศรี"],"overtime_compensation":{"requested":false}}`)
	}

	// -- submit
	made := user.expect("create", create(user, 48, "ประชุม"), 201, "")
	id := made.str("id")
	if made.str("status") != "pending_approval" || made.version() != 1 || !strings.HasPrefix(made.str("booking_no"), "20") ||
		made.obj("requester")["name"] != "สมชาย ทดสอบ" || made.obj("requester")["organization_name"] != "ฝ่ายหนึ่ง" ||
		!reflect.DeepEqual(made.actions(), []string{"edit", "cancel"}) {
		t.Errorf("created: %s", made.raw)
	}
	user.expect("create with a bad body", user.call("POST", "/bookings", `{"purpose":"x"}`), 400, "VALIDATION_FAILED")

	// -- who sees it
	if list := approver.call("GET", "/bookings", ""); list.status != 200 || list.body["total"] != float64(1) {
		t.Errorf("approver of the same org should see it: %s", list.raw)
	}
	if list := stranger.call("GET", "/bookings", ""); list.body["total"] != float64(0) {
		t.Errorf("another org's user sees it: %s", list.raw)
	}
	stranger.expect("stranger GET", stranger.call("GET", "/bookings/"+id, ""), 404, "NOT_FOUND")
	stranger.expect("stranger approve", stranger.call("POST", "/bookings/"+id+"/approve", `{"version":1}`), 404, "NOT_FOUND")
	user.expect("unknown id", user.call("GET", "/bookings/00000000-0000-0000-0000-000000000000", ""), 404, "NOT_FOUND")

	// -- edit, optimistic concurrency
	edited := user.expect("edit", user.call("PATCH", "/bookings/"+id, `{"version":1,"changes":{"purpose":"ประชุมใหม่"}}`), 200, "")
	if edited.str("purpose") != "ประชุมใหม่" || edited.version() != 2 {
		t.Errorf("edited: %s", edited.raw)
	}
	user.expect("stale version", user.call("PATCH", "/bookings/"+id, `{"version":1,"changes":{"purpose":"x"}}`), 409, "VERSION_CONFLICT")
	user.expect("requester cannot approve", user.call("POST", "/bookings/"+id+"/approve", `{"version":2}`), 403, "FORBIDDEN")
	approver.expect("approver cannot edit", approver.call("PATCH", "/bookings/"+id, `{"version":2,"changes":{"purpose":"x"}}`), 403, "FORBIDDEN")

	// -- approve; fleet admin sends it back; requester fixes and resubmits
	approved := approver.expect("approve", approver.call("POST", "/bookings/"+id+"/approve", `{"version":2}`), 200, "")
	if approved.str("status") != "approved" || approved.obj("approval")["approver_name"] != "หัวหน้าหนึ่ง ทดสอบ" ||
		!reflect.DeepEqual(approved.actions(), []string{"reject"}) {
		t.Errorf("approved (approver's view): %s", approved.raw)
	}
	admin.expect("fleet-reject needs a note", admin.call("POST", "/bookings/"+id+"/fleet-reject", `{"version":3}`), 400, "VALIDATION_FAILED")
	sent := admin.expect("fleet-reject", admin.call("POST", "/bookings/"+id+"/fleet-reject", `{"version":3,"note":"ไม่มีรถว่าง"}`), 200, "")
	if sent.str("status") != "fleet_rejected" || sent.str("last_note") != "ไม่มีรถว่าง" {
		t.Errorf("fleet-rejected: %s", sent.raw)
	}
	if r := user.call("GET", "/bookings/"+id, ""); r.str("last_note") != "ไม่มีรถว่าง" || !reflect.DeepEqual(r.actions(), []string{"edit", "resubmit", "cancel"}) {
		t.Errorf("requester sees the reason and can act: %s", r.raw)
	}
	re := user.expect("resubmit with changes", user.call("POST", "/bookings/"+id+"/resubmit", `{"version":4,"changes":{"destination":"เชียงใหม่"}}`), 200, "")
	if re.str("status") != "pending_approval" || re.str("destination") != "เชียงใหม่" || re.body["last_note"] != nil || re.body["approval"] != nil {
		t.Errorf("resubmitted: %s", re.raw)
	}
	approver.expect("approve again", approver.call("POST", "/bookings/"+id+"/approve", `{"version":5}`), 200, "")

	// -- assign; a second booking cannot take the same vehicle
	asg := admin.expect("assign", admin.call("POST", "/bookings/"+id+"/assign", `{"version":6,"vehicle_id":"`+f.v4seat+`","driver_id":"`+f.driver.UserID+`"}`), 200, "")
	if asg.str("status") != "assigned" || asg.obj("assignment")["vehicle_plate"] != "1กก 1111" ||
		asg.obj("assignment")["driver_name"] != "คนขับหนึ่ง ทดสอบ" || asg.obj("assignment")["fleet_admin_name"] != "ผู้จัดรถ ทดสอบ" ||
		asg.body["km_start_suggested"] != 1000.0 {
		t.Errorf("assigned: %s", asg.raw)
	}
	if !strings.Contains(asg.raw, `"km_start_suggested":1000.00`) {
		t.Errorf("odometer lost its decimals: %s", asg.raw)
	}

	second := user.expect("second booking", create(user, 48, "ซ้อนเวลา"), 201, "")
	approver.expect("approve second", approver.call("POST", "/bookings/"+second.str("id")+"/approve", `{"version":1}`), 200, "")
	clash := admin.expect("same vehicle, same time",
		admin.call("POST", "/bookings/"+second.str("id")+"/assign", `{"version":2,"vehicle_id":"`+f.v4seat+`","driver_id":"`+f.driver2.UserID+`"}`), 409, "RESOURCE_CONFLICT")
	cs, _ := clash.body["conflicts"].([]any)
	if len(cs) != 1 || cs[0].(map[string]any)["resource"] != "vehicle" || cs[0].(map[string]any)["booking_no"] != made.str("booking_no") ||
		cs[0].(map[string]any)["booking_id"] != id {
		t.Errorf("conflicts should name the first booking: %s", clash.raw)
	}
	admin.expect("too many seats for the car",
		admin.call("POST", "/bookings/"+second.str("id")+"/assign", `{"version":2,"vehicle_id":"`+f.vBroken+`","driver_id":"`+f.driver2.UserID+`"}`), 422, "VEHICLE_UNAVAILABLE")
	admin.expect("unknown vehicle", admin.call("POST", "/bookings/"+second.str("id")+"/assign",
		`{"version":2,"vehicle_id":"00000000-0000-0000-0000-000000000000","driver_id":"`+f.driver2.UserID+`"}`), 400, "VALIDATION_FAILED")

	// -- cancel the second (still before the trip), reason visible afterwards
	can := user.expect("cancel", user.call("POST", "/bookings/"+second.str("id")+"/cancel", `{"version":2,"note":"เปลี่ยนแผน"}`), 200, "")
	if can.str("status") != "cancelled" || can.str("last_note") != "เปลี่ยนแผน" || len(can.actions()) != 0 {
		t.Errorf("cancelled: %s", can.raw)
	}
	user.expect("cancel twice", user.call("POST", "/bookings/"+second.str("id")+"/cancel", `{"version":3}`), 409, "ILLEGAL_TRANSITION")

	// -- complete: odometer rules
	admin.expect("km_start differs, no reason", admin.call("POST", "/bookings/"+id+"/complete", `{"version":7,"km_start":999,"km_end":1050}`), 422, "KM_START_REASON_REQUIRED")
	admin.expect("km_end not above km_start", admin.call("POST", "/bookings/"+id+"/complete", `{"version":7,"km_start":1000,"km_end":1000}`), 400, "VALIDATION_FAILED")
	done := admin.expect("complete", admin.call("POST", "/bookings/"+id+"/complete", `{"version":7,"km_start":1000,"km_end":1050.5}`), 200, "")
	c := done.obj("completion")
	if done.str("status") != "completed" || c["km_start"] != 1000.0 || c["km_end"] != 1050.5 || c["total_km"] != 50.5 || c["km_start_override_reason"] != nil {
		t.Errorf("completed: %s", done.raw)
	}
	if n := f.count(t, `SELECT count(*) FROM vehicles WHERE id = $1::uuid AND last_odometer = 1050.50`, f.v4seat); n != 1 {
		t.Error("vehicle odometer not advanced to km_end")
	}

	// -- the audit trail as a client reads it
	detail := user.expect("detail", user.call("GET", "/bookings/"+id, ""), 200, "")
	var types []string
	for _, e := range detail.body["events"].([]any) {
		types = append(types, e.(map[string]any)["event_type"].(string))
	}
	want := []string{"submitted", "edited", "approved", "fleet_rejected", "resubmitted", "approved", "assigned", "completed"}
	if !reflect.DeepEqual(types, want) {
		t.Errorf("events = %v, want %v", types, want)
	}
	if ev := detail.body["events"].([]any); ev[0].(map[string]any)["from_status"] != nil || ev[3].(map[string]any)["note"] != "ไม่มีรถว่าง" {
		t.Errorf("event details: %v", ev)
	}

	// -- lists: filters, counts, search
	r := admin.expect("admin list", admin.call("GET", "/bookings?status=completed", ""), 200, "")
	items := r.body["items"].([]any)
	counts := r.body["status_counts"].(map[string]any)
	if len(items) != 1 || items[0].(map[string]any)["vehicle_plate"] != "1กก 1111" || counts["completed"] != float64(1) || counts["cancelled"] != float64(1) {
		t.Errorf("filtered list: %s", r.raw)
	}
	if r := admin.call("GET", "/bookings?q=1%E0%B8%81%E0%B8%81", ""); r.body["total"] != float64(1) {
		t.Errorf("search by plate: %s", r.raw)
	}
	admin.expect("bad status filter", admin.call("GET", "/bookings?status=flying", ""), 400, "VALIDATION_FAILED")
	if r := user.call("GET", "/bookings?page=1&page_size=1&sort=newest", ""); len(r.body["items"].([]any)) != 1 || r.body["total"] != float64(2) {
		t.Errorf("paging: %s", r.raw)
	}

	// -- an approver cannot approve their own booking; another org's approver can
	own := create(approver, 72, "ภารกิจหัวหน้า")
	approver.expect("approver books", own, 201, "")
	approver.expect("self approval", approver.call("POST", "/bookings/"+own.str("id")+"/approve", `{"version":1}`), 422, "SELF_APPROVAL")
	approverOrg2.expect("approver of another org", approverOrg2.call("POST", "/bookings/"+own.str("id")+"/approve", `{"version":1}`), 200, "")

	// -- the session rules still hold on these routes
	anon := &client{t: t, h: h}
	anon.expect("no session", anon.call("GET", "/bookings", ""), 401, "UNAUTHENTICATED")
	bad := &client{t: t, h: h, token: user.token, csrf: "wrong"}
	bad.expect("bad csrf", bad.call("POST", "/bookings", `{}`), 403, "CSRF_INVALID")
}
