package httpapi

import (
	"context"
	"errors"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"

	"carbooking/internal/auth"
	"carbooking/internal/booking"
	"carbooking/internal/fleet"
	"carbooking/internal/people"
	"carbooking/internal/platform/apperr"
)

type stubFleet struct {
	calls int
	p     auth.Principal
	id    string
	f     fleet.Filter
	in    fleet.NewVehicle
	c     fleet.Changes
	list  []fleet.Vehicle
	ret   fleet.Vehicle
	err   error
}

func (s *stubFleet) List(_ context.Context, p auth.Principal, f fleet.Filter) ([]fleet.Vehicle, error) {
	s.calls, s.p, s.f = s.calls+1, p, f
	return s.list, s.err
}
func (s *stubFleet) Get(_ context.Context, p auth.Principal, id string) (fleet.Vehicle, error) {
	s.calls, s.p, s.id = s.calls+1, p, id
	return s.ret, s.err
}
func (s *stubFleet) Create(_ context.Context, p auth.Principal, in fleet.NewVehicle) (fleet.Vehicle, error) {
	s.calls, s.p, s.in = s.calls+1, p, in
	return s.ret, s.err
}
func (s *stubFleet) Update(_ context.Context, p auth.Principal, id string, c fleet.Changes) (fleet.Vehicle, error) {
	s.calls, s.p, s.id, s.c = s.calls+1, p, id, c
	return s.ret, s.err
}
func (s *stubFleet) Delete(_ context.Context, p auth.Principal, id string) error {
	s.calls, s.p, s.id = s.calls+1, p, id
	return s.err
}

type stubPeople struct {
	calls int
	p     auth.Principal
	id    string
	f     people.UserFilter
	nu    people.NewUser
	uc    people.UserChanges
	pc    people.ProfileChanges
	org   people.OrganizationInput

	page people.UserPage
	user people.User
	orgs []people.Organization
	err  error
}

func (s *stubPeople) hit(p auth.Principal) { s.calls++; s.p = p }
func (s *stubPeople) ListUsers(_ context.Context, p auth.Principal, f people.UserFilter) (people.UserPage, error) {
	s.hit(p)
	s.f = f
	return s.page, s.err
}
func (s *stubPeople) GetUser(_ context.Context, p auth.Principal, id string) (people.User, error) {
	s.hit(p)
	s.id = id
	return s.user, s.err
}
func (s *stubPeople) CreateUser(_ context.Context, p auth.Principal, in people.NewUser) (people.User, error) {
	s.hit(p)
	s.nu = in
	return s.user, s.err
}
func (s *stubPeople) UpdateUser(_ context.Context, p auth.Principal, id string, c people.UserChanges) (people.User, error) {
	s.hit(p)
	s.id, s.uc = id, c
	return s.user, s.err
}
func (s *stubPeople) UpdateProfile(_ context.Context, p auth.Principal, c people.ProfileChanges) (people.User, error) {
	s.hit(p)
	s.pc = c
	return s.user, s.err
}
func (s *stubPeople) ListOrganizations(_ context.Context, p auth.Principal) ([]people.Organization, error) {
	s.hit(p)
	return s.orgs, s.err
}
func (s *stubPeople) CreateOrganization(_ context.Context, p auth.Principal, in people.OrganizationInput) (people.Organization, error) {
	s.hit(p)
	s.org = in
	return people.Organization{ID: "o1", Name: in.Name, ShortName: in.ShortName}, s.err
}
func (s *stubPeople) UpdateOrganization(_ context.Context, p auth.Principal, id string, in people.OrganizationInput) (people.Organization, error) {
	s.hit(p)
	s.id, s.org = id, in
	return people.Organization{ID: id, Name: in.Name, ShortName: in.ShortName}, s.err
}

type adminApp struct {
	*app
	fl   *stubFleet
	pe   *stubPeople
	sess loggedIn
}

func newAdminApp(t *testing.T) *adminApp {
	t.Helper()
	fl, pe := &stubFleet{}, &stubPeople{}
	a := newApp(t, func(d *Deps) { d.Fleet, d.People = fl, pe })
	return &adminApp{app: a, fl: fl, pe: pe, sess: a.login("1001", "correct horse")}
}

func (a *adminApp) send(method, path, body string) resp {
	return a.do(req{method: method, path: "/api/v1" + path, body: body, cookie: a.sess.token, csrf: a.sess.csrf})
}

const (
	vID = "11111111-2222-3333-4444-555555555555"
	oID = "aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee"
)

func TestAdminRoutesNeedASessionAndCSRF(t *testing.T) {
	a := newAdminApp(t)
	for _, tc := range []struct{ method, path string }{
		{"GET", "/vehicles"}, {"POST", "/vehicles"}, {"GET", "/vehicles/" + vID}, {"PATCH", "/vehicles/" + vID}, {"DELETE", "/vehicles/" + vID},
		{"GET", "/users"}, {"POST", "/users"}, {"GET", "/users/" + vID}, {"PATCH", "/users/" + vID}, {"PATCH", "/auth/me"},
		{"GET", "/organizations"}, {"POST", "/organizations"}, {"PATCH", "/organizations/" + oID},
	} {
		label := tc.method + " " + tc.path
		wantProblem(t, label+" no session", a.do(req{method: tc.method, path: "/api/v1" + tc.path, body: `{}`}), 401, "UNAUTHENTICATED")
		if tc.method != "GET" {
			wantProblem(t, label+" no CSRF", a.do(req{method: tc.method, path: "/api/v1" + tc.path, body: `{}`, cookie: a.sess.token}), 403, "CSRF_INVALID")
		}
	}
	forced := a.login("3003", "first password")
	wantProblem(t, "must change password", a.do(req{method: "GET", path: "/api/v1/organizations", cookie: forced.token}), 403, "PASSWORD_CHANGE_REQUIRED")
	if res := a.do(req{method: "PATCH", path: "/api/v1/auth/me", body: `{"first_name":"x"}`, cookie: forced.token, csrf: forced.csrf}); res.Code != 403 {
		t.Errorf("profile edit before the forced password change: %d", res.Code)
	}
	if a.fl.calls != 0 || a.pe.calls != 0 {
		t.Error("an unauthenticated request reached a service")
	}
	// absent services => routes absent
	bare := newApp(t)
	s := bare.login("1001", "correct horse")
	for _, p := range []string{"/vehicles", "/users", "/organizations"} {
		if res := bare.do(req{method: "GET", path: "/api/v1" + p, cookie: s.token}); res.Code != http.StatusNotFound {
			t.Errorf("%s served without a service: %d", p, res.Code)
		}
	}
}

func TestVehicleEndpoints(t *testing.T) {
	a := newAdminApp(t)
	a.fl.ret = fleet.Vehicle{ID: vID, Plate: "1กก 1234", Type: "รถตู้", Seats: 9, Status: fleet.StatusAvailable, LastOdometer: 12345_60}

	res := a.send("POST", "/vehicles", `{"plate":"1กก 1234","vehicle_type":"รถตู้","seats":9,"status":"unavailable","last_odometer":12345.6}`)
	if res.Code != 201 {
		t.Fatalf("%d %s", res.Code, res.Body)
	}
	if a.fl.in != (fleet.NewVehicle{Plate: "1กก 1234", Type: "รถตู้", Seats: 9, Status: fleet.StatusUnavailable, LastOdometer: 12345_60}) {
		t.Errorf("input: %+v", a.fl.in)
	}
	if a.fl.p.UserID != "u1" || a.fl.p.Role != auth.RoleUser {
		t.Errorf("principal comes from the session: %+v", a.fl.p)
	}
	m := decodeMap(t, res)
	if m["id"] != vID || m["vehicle_type"] != "รถตู้" || m["seats"] != float64(9) || m["status"] != "available" ||
		!strings.Contains(res.Body.String(), `"last_odometer":12345.60`) {
		t.Errorf("body: %s", res.Body)
	}

	a.send("POST", "/vehicles", `{"plate":"p","vehicle_type":"t","seats":2}`)
	if a.fl.in.Status != "" || a.fl.in.LastOdometer != 0 {
		t.Errorf("optional fields default to zero values for the domain to fill: %+v", a.fl.in)
	}
	n := a.fl.calls
	for label, body := range map[string]string{
		"seats missing":     `{"plate":"p","vehicle_type":"t"}`,
		"seats a string":    `{"plate":"p","vehicle_type":"t","seats":"4"}`,
		"seats fractional":  `{"plate":"p","vehicle_type":"t","seats":4.5}`,
		"odometer string":   `{"plate":"p","vehicle_type":"t","seats":4,"last_odometer":"5"}`,
		"odometer decimals": `{"plate":"p","vehicle_type":"t","seats":4,"last_odometer":5.123}`,
		"unknown field":     `{"plate":"p","vehicle_type":"t","seats":4,"id":"x"}`,
		"plate a number":    `{"plate":1,"vehicle_type":"t","seats":4}`,
	} {
		wantProblem(t, label, a.send("POST", "/vehicles", body), 400, "VALIDATION_FAILED")
	}
	if a.fl.calls != n {
		t.Error("an unparseable body reached the service")
	}

	// update: absent stays nil
	if res := a.send("PATCH", "/vehicles/"+vID, `{"seats":5,"status":"unavailable"}`); res.Code != 200 {
		t.Fatalf("%d %s", res.Code, res.Body)
	}
	c := a.fl.c
	if a.fl.id != vID || c.Plate != nil || c.Type != nil || *c.Seats != 5 || *c.Status != fleet.StatusUnavailable {
		t.Errorf("changes: %s %+v", a.fl.id, c)
	}
	wantProblem(t, "odometer is not editable", a.send("PATCH", "/vehicles/"+vID, `{"last_odometer":5}`), 400, "VALIDATION_FAILED")

	// get / delete
	if res := a.send("GET", "/vehicles/"+vID, ""); res.Code != 200 || a.fl.id != vID {
		t.Errorf("get: %d", res.Code)
	}
	res = a.send("DELETE", "/vehicles/"+vID, "")
	if res.Code != 204 || res.Body.Len() != 0 {
		t.Errorf("delete: %d %q", res.Code, res.Body)
	}

	// list: query -> filter, empty list is [] not null
	a.fl.list = nil
	res = a.send("GET", "/vehicles?q=%E0%B8%81%E0%B8%81&status=available", "")
	if res.Code != 200 || strings.TrimSpace(res.Body.String()) != "[]" || a.fl.f != (fleet.Filter{Search: "กก", Status: fleet.StatusAvailable}) {
		t.Errorf("list: %d %q %+v", res.Code, res.Body, a.fl.f)
	}
	a.fl.list = []fleet.Vehicle{{ID: "x", Plate: "p", Type: "t", Seats: 1, Status: fleet.StatusUnavailable, LastOdometer: 5}}
	if res := a.send("GET", "/vehicles", ""); !strings.Contains(res.Body.String(), `"last_odometer":0.05`) {
		t.Errorf("list body: %s", res.Body)
	}
}

func TestVehicleErrorsMapToProblems(t *testing.T) {
	a := newAdminApp(t)
	for _, tc := range []struct {
		err    error
		status int
		code   string
	}{
		{auth.ErrForbidden, 403, "FORBIDDEN"},
		{fleet.ErrNotFound, 404, "NOT_FOUND"},
		{&apperr.DuplicateError{Field: "plate"}, 409, "DUPLICATE"},
		{apperr.ErrInUse, 409, "IN_USE"},
		{apperr.Invalid("seats", "must be between 1 and 100"), 400, "VALIDATION_FAILED"},
	} {
		a.fl.err = tc.err
		wantProblem(t, tc.code, a.send("DELETE", "/vehicles/"+vID, ""), tc.status, tc.code)
	}
	a.fl.err = &apperr.DuplicateError{Field: "plate"}
	p := wantProblem(t, "duplicate carries the field", a.send("POST", "/vehicles", `{"plate":"p","vehicle_type":"t","seats":2}`), 409, "DUPLICATE")
	if len(p.Errors) != 1 || p.Errors[0].Field != "plate" {
		t.Errorf("errors: %+v", p.Errors)
	}
}

func sampleUser() people.User {
	return people.User{
		ID: vID, EmployeeID: "1001", FirstName: "สมชาย", LastName: "ใจดี",
		Org: people.Organization{ID: oID, Name: "ฝ่ายหนึ่ง", ShortName: "ฝ1"}, Role: auth.RoleApprover,
		Mobile: "0812345678", Email: "a@b.co", IsActive: true, MustChangePassword: true,
		CreatedAt: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC),
	}
}

func TestUserEndpoints(t *testing.T) {
	a := newAdminApp(t)
	a.pe.user = sampleUser()

	res := a.send("POST", "/users", `{"employee_id":"1001","password":"a long enough pw","first_name":"สมชาย","last_name":"ใจดี",
		"organization_id":"`+oID+`","role":"approver","mobile_number":"0812345678","email":"a@b.co"}`)
	if res.Code != 201 {
		t.Fatalf("%d %s", res.Code, res.Body)
	}
	want := people.NewUser{EmployeeID: "1001", Password: "a long enough pw", FirstName: "สมชาย", LastName: "ใจดี", OrgID: oID, Role: auth.RoleApprover, Mobile: "0812345678", Email: "a@b.co"}
	if a.pe.nu != want {
		t.Errorf("input: %+v", a.pe.nu)
	}
	m := decodeMap(t, res)
	org := m["organization"].(map[string]any)
	if m["id"] != vID || m["employee_id"] != "1001" || m["role"] != "approver" || m["mobile_number"] != "0812345678" || m["email"] != "a@b.co" ||
		m["is_active"] != true || m["must_change_password"] != true || m["created_at"] != "2026-01-02T03:04:05Z" ||
		org["id"] != oID || org["short_name"] != "ฝ1" {
		t.Errorf("body: %s", res.Body)
	}
	for _, secret := range []string{"password", "password_hash", "hash"} {
		if _, has := m[secret]; has {
			t.Errorf("response exposes %q", secret)
		}
	}
	// no email: null both ways
	a.pe.user.Email = ""
	if m := decodeMap(t, a.send("GET", "/users/"+vID, "")); m["email"] != nil || a.pe.id != vID {
		t.Errorf("get: %v id=%s", m["email"], a.pe.id)
	}
	a.send("POST", "/users", `{"employee_id":"1","password":"a long enough pw","first_name":"a","last_name":"b","organization_id":"`+oID+`","role":"user","mobile_number":"0812345678","email":null}`)
	if a.pe.nu.Email != "" {
		t.Errorf("null email: %+v", a.pe.nu)
	}
	n := a.pe.calls
	for label, body := range map[string]string{
		"unknown field (is_active)": `{"employee_id":"1","password":"x","first_name":"a","last_name":"b","organization_id":"o","role":"user","mobile_number":"1","is_active":false}`,
		"must_change_password":      `{"must_change_password":false}`,
		"role as number":            `{"role":1}`,
	} {
		wantProblem(t, label, a.send("POST", "/users", body), 400, "VALIDATION_FAILED")
	}
	if a.pe.calls != n {
		t.Error("unparseable body reached the service")
	}

	// update: absent / null / value for the email are three different things
	a.send("PATCH", "/users/"+vID, `{"is_active":false,"role":"driver","organization_id":"`+oID+`","first_name":"x","last_name":"y","mobile_number":"0811111111"}`)
	c := a.pe.uc
	if a.pe.id != vID || c.IsActive == nil || *c.IsActive || *c.Role != auth.RoleDriver || *c.OrgID != oID || *c.FirstName != "x" || *c.LastName != "y" || *c.Mobile != "0811111111" {
		t.Errorf("changes: %+v", c)
	}
	if c.Email != nil {
		t.Errorf("absent email must stay nil, got %q", *c.Email)
	}
	a.send("PATCH", "/users/"+vID, `{"email":null}`)
	if c := a.pe.uc; c.Email == nil || *c.Email != "" || c.IsActive != nil || c.Role != nil {
		t.Errorf("null email = clear: %+v", c)
	}
	a.send("PATCH", "/users/"+vID, `{"email":"n@x.co"}`)
	if c := a.pe.uc; c.Email == nil || *c.Email != "n@x.co" {
		t.Errorf("email: %+v", c)
	}
	wantProblem(t, "email as number", a.send("PATCH", "/users/"+vID, `{"email":5}`), 400, "VALIDATION_FAILED")
	wantProblem(t, "password is not editable here", a.send("PATCH", "/users/"+vID, `{"password":"x"}`), 400, "VALIDATION_FAILED")
	wantProblem(t, "employee id is not editable", a.send("PATCH", "/users/"+vID, `{"employee_id":"x"}`), 400, "VALIDATION_FAILED")

	a.pe.err = people.ErrSelfLockout
	wantProblem(t, "self lockout", a.send("PATCH", "/users/"+vID, `{"is_active":false}`), 422, "SELF_LOCKOUT")
	a.pe.err = &apperr.DuplicateError{Field: "employee_id"}
	p := wantProblem(t, "duplicate employee id", a.send("POST", "/users", `{}`), 409, "DUPLICATE")
	if len(p.Errors) != 1 || p.Errors[0].Field != "employee_id" {
		t.Errorf("errors: %+v", p.Errors)
	}
	a.pe.err = people.ErrNotFound
	wantProblem(t, "unknown user", a.send("GET", "/users/"+vID, ""), 404, "NOT_FOUND")
}

func TestListUsersParameters(t *testing.T) {
	a := newAdminApp(t)
	a.pe.page = people.UserPage{Items: []people.User{sampleUser()}, Page: 2, PageSize: 5, Total: 11}
	res := a.send("GET", "/users?q=%E0%B8%AA%E0%B8%A1&role=driver&organization_id="+oID+"&is_active=false&page=2&page_size=5", "")
	if res.Code != 200 {
		t.Fatalf("%d %s", res.Code, res.Body)
	}
	f := a.pe.f
	if f.Search != "สม" || f.Role != auth.RoleDriver || f.OrgID != oID || f.Active == nil || *f.Active || f.Page != 2 || f.PageSize != 5 {
		t.Errorf("filter: %+v", f)
	}
	m := decodeMap(t, res)
	if m["page"] != float64(2) || m["page_size"] != float64(5) || m["total"] != float64(11) || len(m["items"].([]any)) != 1 {
		t.Errorf("page: %s", res.Body)
	}
	a.pe.page = people.UserPage{}
	res = a.send("GET", "/users", "")
	if a.pe.f.Active != nil || !strings.Contains(res.Body.String(), `"items":[]`) {
		t.Errorf("no params: %+v %s", a.pe.f, res.Body)
	}
	a.send("GET", "/users?is_active=true", "")
	if a.pe.f.Active == nil || !*a.pe.f.Active {
		t.Error("is_active=true")
	}
	n := a.pe.calls
	p := wantProblem(t, "bad params", a.send("GET", "/users?page=x&page_size=1.5&is_active=yes", ""), 400, "VALIDATION_FAILED")
	got := map[string]bool{}
	for _, e := range p.Errors {
		got[e.Field] = true
	}
	if !got["page"] || !got["page_size"] || !got["is_active"] {
		t.Errorf("errors: %+v", p.Errors)
	}
	for _, q := range []string{"page=0", "page=-1", "page_size=0", "page_size=-3"} {
		wantProblem(t, q, a.send("GET", "/users?"+q, ""), 400, "VALIDATION_FAILED")
	}
	for _, v := range []string{"1", "0", "TRUE", "t"} {
		wantProblem(t, "is_active="+v, a.send("GET", "/users?is_active="+v, ""), 400, "VALIDATION_FAILED")
	}
	if a.pe.calls != n {
		t.Error("bad params reached the service")
	}
}

func TestUpdateMyProfile(t *testing.T) {
	a := newAdminApp(t)
	a.pe.user = sampleUser()
	res := a.send("PATCH", "/auth/me", `{"first_name":"ใหม่","mobile_number":"0899999999","email":null}`)
	if res.Code != 200 {
		t.Fatalf("%d %s", res.Code, res.Body)
	}
	c := a.pe.pc
	if *c.FirstName != "ใหม่" || *c.Mobile != "0899999999" || c.LastName != nil || c.Email == nil || *c.Email != "" {
		t.Errorf("changes: %+v", c)
	}
	if a.pe.p.UserID != "u1" {
		t.Errorf("the id comes from the session, got %+v", a.pe.p)
	}
	m := decodeMap(t, res)
	if m["csrf_token"] != a.sess.csrf || m["user"].(map[string]any)["employee_id"] != "1001" {
		t.Errorf("must answer with the Me shape: %s", res.Body)
	}
	// role, organisation and active flag are not part of the profile
	for _, f := range []string{`"role":"admin"`, `"organization_id":"` + oID + `"`, `"is_active":true`, `"employee_id":"x"`, `"must_change_password":false`} {
		wantProblem(t, f, a.send("PATCH", "/auth/me", `{`+f+`}`), 400, "VALIDATION_FAILED")
	}
	a.pe.err = apperr.Invalid("changes", "nothing to change")
	wantProblem(t, "nothing to change", a.send("PATCH", "/auth/me", `{}`), 400, "VALIDATION_FAILED")
}

func TestOrganizationEndpoints(t *testing.T) {
	a := newAdminApp(t)
	a.pe.orgs = []people.Organization{{ID: oID, Name: "ฝ่ายหนึ่ง", ShortName: "ฝ1"}}
	res := a.send("GET", "/organizations", "") // the stub session is a plain user: the list is open to everyone
	if res.Code != 200 || !strings.Contains(res.Body.String(), `"short_name":"ฝ1"`) || a.pe.p.Role != auth.RoleUser {
		t.Errorf("list: %d %s", res.Code, res.Body)
	}
	a.pe.orgs = nil
	if res := a.send("GET", "/organizations", ""); strings.TrimSpace(res.Body.String()) != "[]" {
		t.Errorf("empty list: %s", res.Body)
	}
	res = a.send("POST", "/organizations", `{"name":"กองใหม่","short_name":"กม"}`)
	if m := decodeMap(t, res); res.Code != 201 || a.pe.org != (people.OrganizationInput{Name: "กองใหม่", ShortName: "กม"}) || m["name"] != "กองใหม่" {
		t.Errorf("create: %d %s", res.Code, res.Body)
	}
	res = a.send("PATCH", "/organizations/"+oID, `{"name":"ชื่อใหม่","short_name":"ช"}`)
	if m := decodeMap(t, res); res.Code != 200 || a.pe.id != oID || m["id"] != oID || a.pe.org.Name != "ชื่อใหม่" {
		t.Errorf("update: %d %s", res.Code, res.Body)
	}
	wantProblem(t, "unknown field", a.send("POST", "/organizations", `{"name":"x","short_name":"y","id":"z"}`), 400, "VALIDATION_FAILED")
	a.pe.err = &apperr.DuplicateError{Field: "name"}
	wantProblem(t, "duplicate", a.send("POST", "/organizations", `{"name":"x","short_name":"y"}`), 409, "DUPLICATE")
	a.pe.err = auth.ErrForbidden
	wantProblem(t, "forbidden", a.send("POST", "/organizations", `{"name":"x","short_name":"y"}`), 403, "FORBIDDEN")
}

func TestClassifyAdminErrors(t *testing.T) {
	for _, tc := range []struct {
		err    error
		status int
		code   string
	}{
		{fleet.ErrNotFound, 404, "NOT_FOUND"},
		{people.ErrNotFound, 404, "NOT_FOUND"},
		{people.ErrSelfLockout, 422, "SELF_LOCKOUT"},
		{apperr.ErrInUse, 409, "IN_USE"},
		{&apperr.DuplicateError{Field: "name"}, 409, "DUPLICATE"},
		{apperr.Invalid("x", "y"), 400, "VALIDATION_FAILED"},
		{booking.ErrNotFound, 404, "NOT_FOUND"},
	} {
		p := classify(errors.Join(errors.New("context"), tc.err))
		if p.Status != tc.status || p.Code != tc.code {
			t.Errorf("%v: got %d %s", tc.err, p.Status, p.Code)
		}
	}
	// the booking package's own names for the shared types still produce the same problem
	var _ error = &booking.ValidationError{Fields: []booking.FieldError{{Field: "a", Message: "b"}}}
	if p := classify(&booking.ValidationError{Fields: []booking.FieldError{{Field: "a", Message: "b"}}}); p.Code != "VALIDATION_FAILED" || len(p.Errors) != 1 {
		t.Errorf("%+v", p)
	}
	_ = reflect.DeepEqual
}
