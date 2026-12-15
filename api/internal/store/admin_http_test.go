package store

import (
	"io"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"

	"carbooking/internal/auth"
	"carbooking/internal/fleet"
	"carbooking/internal/httpapi"
	"carbooking/internal/people"
	"carbooking/internal/platform/clock"
)

// Vehicles, users, organisations and the profile, driven over HTTP against real Postgres.
func TestAdminScreensOverHTTP(t *testing.T) {
	f := setup(t)
	hash, _ := fastHasher.Hash("correct horse")
	if _, err := f.pool.Exec(ctx, `UPDATE users SET password_hash = $1, must_change_password = false`, hash); err != nil {
		t.Fatal(err)
	}
	authSvc := auth.NewService(f.store, fastHasher, clock.System{}, auth.Options{SessionTTL: time.Hour})
	h := httpapi.NewHandler(httpapi.Deps{
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), DB: f.pool, Auth: authSvc,
		Commands: f.svc, Queries: f.queries(),
		Fleet: fleet.NewService(f.store.Fleet()), People: people.NewService(f.store.People(), fastHasher),
	})
	login := func(emp, pw string) *client {
		t.Helper()
		c := &client{t: t, h: h}
		r := c.call("POST", "/auth/login", `{"employee_id":"`+emp+`","password":"`+pw+`"}`)
		c.expect("login "+emp, r, 200, "")
		c.token, c.csrf = r.session, r.str("csrf_token")
		return c
	}
	admin, user := login("e4", "correct horse"), login("e1", "correct horse")

	// ---- everyone but admins is refused, org list is open
	for _, c := range []*client{user, login("e2", "correct horse"), login("e5", "correct horse")} {
		c.expect("vehicles", c.call("GET", "/vehicles", ""), 403, "FORBIDDEN")
		c.expect("users", c.call("GET", "/users", ""), 403, "FORBIDDEN")
		c.expect("create org", c.call("POST", "/organizations", `{"name":"x","short_name":"y"}`), 403, "FORBIDDEN")
		c.expect("orgs", c.call("GET", "/organizations", ""), 200, "")
	}

	// ---- vehicles
	made := admin.expect("create vehicle", admin.call("POST", "/vehicles",
		`{"plate":"  7ฮฮ 7777 ","vehicle_type":"รถตู้","seats":12,"last_odometer":1500.5}`), 201, "")
	vid := made.str("id")
	if made.str("plate") != "7ฮฮ 7777" || made.str("status") != "available" || !strings.Contains(made.raw, `"last_odometer":1500.50`) {
		t.Errorf("created vehicle: %s", made.raw)
	}
	admin.expect("duplicate plate", admin.call("POST", "/vehicles", `{"plate":"7ฮฮ 7777","vehicle_type":"x","seats":2}`), 409, "DUPLICATE")
	admin.expect("bad seats", admin.call("POST", "/vehicles", `{"plate":"8","vehicle_type":"x","seats":0}`), 400, "VALIDATION_FAILED")
	if r := admin.call("PATCH", "/vehicles/"+vid, `{"status":"unavailable","seats":10}`); r.status != 200 || r.str("status") != "unavailable" || r.body["seats"] != float64(10) {
		t.Errorf("patch: %s", r.raw)
	}
	admin.expect("nothing to change", admin.call("PATCH", "/vehicles/"+vid, `{}`), 400, "VALIDATION_FAILED")
	admin.expect("get", admin.call("GET", "/vehicles/"+vid, ""), 200, "")
	admin.expect("unknown id", admin.call("GET", "/vehicles/"+noSuchID, ""), 404, "NOT_FOUND")
	admin.expect("malformed id", admin.call("GET", "/vehicles/abc", ""), 404, "NOT_FOUND")
	list := admin.call("GET", "/vehicles?status=unavailable&q=7%E0%B8%AE", "")
	if list.status != 200 || !strings.HasPrefix(list.raw, `[{`) || !strings.Contains(list.raw, vid) || strings.Contains(list.raw, "1กก 1111") {
		t.Errorf("filtered list: %s", list.raw)
	}
	admin.expect("bad status filter", admin.call("GET", "/vehicles?status=gone", ""), 400, "VALIDATION_FAILED")
	if r := admin.call("GET", "/vehicles?q=nothing-matches", ""); r.status != 200 || strings.TrimSpace(r.raw) != "[]" {
		t.Errorf("empty list: %q", r.raw)
	}
	// a vehicle that has been used cannot be deleted, an unused one can
	b := f.approved(t, slot(60))
	if _, err := f.assign(b, f.v4seat, f.driver); err != nil {
		t.Fatal(err)
	}
	admin.expect("delete assigned vehicle", admin.call("DELETE", "/vehicles/"+f.v4seat, ""), 409, "IN_USE")
	admin.expect("delete unused", admin.call("DELETE", "/vehicles/"+vid, ""), 204, "")
	admin.expect("deleted is gone", admin.call("GET", "/vehicles/"+vid, ""), 404, "NOT_FOUND")
	admin.expect("delete again", admin.call("DELETE", "/vehicles/"+vid, ""), 404, "NOT_FOUND")

	// ---- organisations
	org := admin.expect("create org", admin.call("POST", "/organizations", `{"name":"กองยานพาหนะ","short_name":"กยพ"}`), 201, "")
	admin.expect("duplicate org", admin.call("POST", "/organizations", `{"name":"กองยานพาหนะ","short_name":"x"}`), 409, "DUPLICATE")
	admin.expect("rename org", admin.call("PATCH", "/organizations/"+org.str("id"), `{"name":"กองยานพาหนะและขนส่ง","short_name":"กยข"}`), 200, "")
	if r := user.call("GET", "/organizations", ""); r.status != 200 || !strings.Contains(r.raw, "กองยานพาหนะและขนส่ง") {
		t.Errorf("org list for a plain user: %s", r.raw)
	}

	// ---- users
	created := admin.expect("create user", admin.call("POST", "/users", `{"employee_id":"7001","password":"an initial secret","first_name":"สุดา","last_name":"รักงาน",
		"organization_id":"`+org.str("id")+`","role":"driver","mobile_number":"0855555555"}`), 201, "")
	nid := created.str("id")
	if created.body["email"] != nil || created.body["must_change_password"] != true || created.obj("organization")["name"] != "กองยานพาหนะและขนส่ง" {
		t.Errorf("created user: %s", created.raw)
	}
	if strings.Contains(created.raw, "secret") || strings.Contains(created.raw, "argon") {
		t.Errorf("response leaks credentials: %s", created.raw)
	}
	admin.expect("duplicate employee id", admin.call("POST", "/users", `{"employee_id":"7001","password":"an initial secret","first_name":"a","last_name":"b",
		"organization_id":"`+org.str("id")+`","role":"user","mobile_number":"0855555555"}`), 409, "DUPLICATE")
	if r := admin.call("POST", "/users", `{"employee_id":"7002","password":"x","first_name":"a","last_name":"b","organization_id":"`+noSuchID+`","role":"user","mobile_number":"1"}`); r.status != 400 || r.code() != "VALIDATION_FAILED" {
		t.Errorf("invalid user: %s", r.raw)
	} else if !strings.Contains(r.raw, "mobile_number") || !strings.Contains(r.raw, "password") {
		t.Errorf("all field errors must be reported: %s", r.raw)
	}
	// an organisation that does not exist is only discovered by the database, and is still a field error
	if r := admin.call("POST", "/users", `{"employee_id":"7002","password":"an initial secret","first_name":"a","last_name":"b","organization_id":"`+noSuchID+`","role":"user","mobile_number":"0855555555"}`); r.status != 400 ||
		!strings.Contains(r.raw, `"field":"organization_id"`) {
		t.Errorf("unknown organisation: %s", r.raw)
	}
	if n := f.count(t, `SELECT count(*) FROM users WHERE employee_id = '7002'`); n != 0 {
		t.Error("refused user was stored")
	}
	// the new account can sign in, but only to change the password
	newbie := login("7001", "an initial secret")
	newbie.expect("blocked until password change", newbie.call("GET", "/organizations", ""), 403, "PASSWORD_CHANGE_REQUIRED")

	// get / filter / page
	admin.expect("get user", admin.call("GET", "/users/"+nid, ""), 200, "")
	page := admin.call("GET", "/users?role=driver&page=1&page_size=2", "")
	if page.status != 200 || page.body["total"] != float64(3) || len(page.body["items"].([]any)) != 2 || page.body["page_size"] != float64(2) {
		t.Errorf("page: %s", page.raw)
	}
	if r := admin.call("GET", "/users?q=7001", ""); len(r.body["items"].([]any)) != 1 {
		t.Errorf("search: %s", r.raw)
	}
	admin.expect("bad page", admin.call("GET", "/users?page=0", ""), 400, "VALIDATION_FAILED")

	// email: set, keep, clear (null)
	if r := admin.call("PATCH", "/users/"+nid, `{"email":"suda@example.com"}`); r.str("email") != "suda@example.com" {
		t.Errorf("set email: %s", r.raw)
	}
	if r := admin.call("PATCH", "/users/"+nid, `{"first_name":"สุดาวดี"}`); r.str("email") != "suda@example.com" || r.str("first_name") != "สุดาวดี" {
		t.Errorf("email must survive an unrelated patch: %s", r.raw)
	}
	if r := admin.call("PATCH", "/users/"+nid, `{"email":null}`); r.status != 200 || r.body["email"] != nil {
		t.Errorf("null clears the email: %s", r.raw)
	}
	admin.expect("bad email", admin.call("PATCH", "/users/"+nid, `{"email":"nope"}`), 400, "VALIDATION_FAILED")

	// self-lockout
	myID := u2ID(t, f, "e4")
	admin.expect("deactivate self", admin.call("PATCH", "/users/"+myID, `{"is_active":false}`), 422, "SELF_LOCKOUT")
	admin.expect("demote self", admin.call("PATCH", "/users/"+myID, `{"role":"user"}`), 422, "SELF_LOCKOUT")
	admin.expect("rename self", admin.call("PATCH", "/users/"+myID, `{"first_name":"ผู้จัดรถ"}`), 200, "")

	// a deactivated user is signed out at once and cannot sign in again
	driverSess := login("e5", "correct horse")
	driverSess.expect("alive", driverSess.call("GET", "/auth/me", ""), 200, "")
	admin.expect("deactivate driver", admin.call("PATCH", "/users/"+u2ID(t, f, "e5"), `{"is_active":false}`), 200, "")
	driverSess.expect("session ended", driverSess.call("GET", "/auth/me", ""), 401, "UNAUTHENTICATED")
	bad := &client{t: t, h: h}
	bad.expect("login refused", bad.call("POST", "/auth/login", `{"employee_id":"e5","password":"correct horse"}`), 401, "")
	if r := admin.call("GET", "/users?is_active=false", ""); len(r.body["items"].([]any)) != 1 {
		t.Errorf("inactive list: %s", r.raw)
	}

	// a role change applies to the very next request of an open session
	approver := login("e2", "correct horse")
	approver.expect("approver is not an admin", approver.call("GET", "/users", ""), 403, "FORBIDDEN")
	admin.expect("promote", admin.call("PATCH", "/users/"+u2ID(t, f, "e2"), `{"role":"admin"}`), 200, "")
	approver.expect("now an admin", approver.call("GET", "/users", ""), 200, "")

	// ---- my profile
	me := user.call("PATCH", "/auth/me", `{"first_name":"ชื่อใหม่","mobile_number":"0866666666","email":"me@example.com"}`)
	if me.status != 200 || me.obj("user")["first_name"] != "ชื่อใหม่" || me.obj("user")["mobile_number"] != "0866666666" ||
		me.obj("user")["email"] != "me@example.com" || me.str("csrf_token") != user.csrf || me.obj("user")["role"] != "user" {
		t.Errorf("profile: %s", me.raw)
	}
	if r := user.call("GET", "/auth/me", ""); r.obj("user")["first_name"] != "ชื่อใหม่" {
		t.Errorf("profile not persisted: %s", r.raw)
	}
	user.expect("role is not part of the profile", user.call("PATCH", "/auth/me", `{"role":"admin"}`), 400, "VALIDATION_FAILED")
	user.expect("empty profile edit", user.call("PATCH", "/auth/me", `{}`), 400, "VALIDATION_FAILED")
	user.expect("bad mobile", user.call("PATCH", "/auth/me", `{"mobile_number":"123"}`), 400, "VALIDATION_FAILED")
	if r := user.call("PATCH", "/auth/me", `{"email":null}`); r.obj("user")["email"] != nil {
		t.Errorf("clear email: %s", r.raw)
	}
	// without the CSRF header the same call is refused
	noCSRF := &client{t: t, h: h, token: user.token}
	noCSRF.csrf = ""
	if r := noCSRF.call("PATCH", "/auth/me", `{"first_name":"x"}`); r.status != http.StatusForbidden {
		t.Errorf("no csrf: %d", r.status)
	}
}
