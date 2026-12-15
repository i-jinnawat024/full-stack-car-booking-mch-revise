package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"carbooking/internal/auth"
	"carbooking/internal/auth/authtest"
	"carbooking/internal/booking"
)

var fastHasher = auth.Argon2id{MemoryKiB: 8, Time: 1, Threads: 1, SaltLen: 16, KeyLen: 32}

type fakeClock struct{ t time.Time }

func (c *fakeClock) Now() time.Time { return c.t }

type app struct {
	t       *testing.T
	h       http.Handler
	store   *authtest.MemStore
	clock   *fakeClock
	secure  bool
	proxies int
}

func newApp(t *testing.T, mut ...func(*Deps)) *app {
	t.Helper()
	st := authtest.NewMemStore()
	clk := &fakeClock{t: time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC)}
	svc := auth.NewService(st, fastHasher, clk, auth.Options{SessionTTL: time.Hour})
	add := func(id, emp, pw string, role auth.Role, mustChange bool) {
		h, _ := fastHasher.Hash(pw)
		st.Add(auth.Account{ID: id, EmployeeID: emp, FirstName: "สมชาย", LastName: id, Role: role, IsActive: true,
			Mobile: "0812345678", Email: id + "@example.test", MustChangePassword: mustChange,
			Org: auth.Organization{ID: "org1", Name: "ฝ่ายหนึ่ง", ShortName: "ฝ1"}, PasswordHash: h,
			CreatedAt: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)})
	}
	add("u1", "1001", "correct horse", auth.RoleUser, false)
	add("adm", "9000", "admin password", auth.RoleAdmin, false)
	add("new", "3003", "first password", auth.RoleUser, true)
	d := Deps{Logger: quiet, Auth: svc}
	for _, m := range mut {
		m(&d)
	}
	return &app{t: t, h: NewHandler(d), store: st, clock: clk, secure: d.CookieSecure}
}

type resp struct {
	*httptest.ResponseRecorder
}

func (r resp) problem() problem {
	var p problem
	_ = json.Unmarshal(r.Body.Bytes(), &p)
	return p
}

func (r resp) cookie() *http.Cookie {
	for _, c := range r.Result().Cookies() {
		if c.Name == cookieName {
			return c
		}
	}
	return nil
}

type req struct {
	method, path, body string
	cookie             string
	csrf               string
	ctype              string
	header             map[string]string
	remote             string
}

func (a *app) do(q req) resp {
	a.t.Helper()
	r := httptest.NewRequest(q.method, q.path, strings.NewReader(q.body))
	if q.body != "" {
		ct := q.ctype
		if ct == "" {
			ct = "application/json"
		}
		r.Header.Set("Content-Type", ct)
	}
	if q.cookie != "" {
		r.AddCookie(&http.Cookie{Name: cookieName, Value: q.cookie})
	}
	if q.csrf != "" {
		r.Header.Set(csrfHeader, q.csrf)
	}
	for k, v := range q.header {
		r.Header.Set(k, v)
	}
	if q.remote != "" {
		r.RemoteAddr = q.remote
	}
	rec := httptest.NewRecorder()
	a.h.ServeHTTP(rec, r)
	return resp{rec}
}

type loggedIn struct {
	token, csrf string
	me          meJSON
}

func (a *app) login(emp, pw string) loggedIn {
	a.t.Helper()
	res := a.do(req{method: "POST", path: "/api/v1/auth/login", body: `{"employee_id":"` + emp + `","password":"` + pw + `"}`})
	if res.Code != 200 {
		a.t.Fatalf("login %s: %d %s", emp, res.Code, res.Body)
	}
	var me meJSON
	_ = json.Unmarshal(res.Body.Bytes(), &me)
	return loggedIn{token: res.cookie().Value, csrf: me.CSRFToken, me: me}
}

func (l loggedIn) post(path, body string) req {
	return req{method: "POST", path: path, body: body, cookie: l.token, csrf: l.csrf}
}

func wantProblem(t *testing.T, label string, r resp, status int, code string) problem {
	t.Helper()
	p := r.problem()
	if r.Code != status || p.Code != code {
		t.Errorf("%s: got %d %q (%s), want %d %q", label, r.Code, p.Code, r.Body, status, code)
	}
	if ct := r.Header().Get("Content-Type"); ct != "application/problem+json" {
		t.Errorf("%s: content-type %q", label, ct)
	}
	return p
}

func TestLoginSuccess(t *testing.T) {
	a := newApp(t, func(d *Deps) { d.CookieSecure = true })
	res := a.do(req{method: "POST", path: "/api/v1/auth/login", body: `{"employee_id":"1001","password":"correct horse"}`})
	if res.Code != 200 {
		t.Fatalf("%d %s", res.Code, res.Body)
	}

	var raw map[string]any
	_ = json.Unmarshal(res.Body.Bytes(), &raw)
	user := raw["user"].(map[string]any)
	for _, forbidden := range []string{"password", "password_hash", "token", "session"} {
		if _, ok := user[forbidden]; ok {
			t.Errorf("user object exposes %q", forbidden)
		}
	}
	org := user["organization"].(map[string]any)
	if user["employee_id"] != "1001" || user["role"] != "user" || user["mobile_number"] != "0812345678" ||
		user["email"] != "u1@example.test" || user["created_at"] != "2026-01-02T03:04:05Z" ||
		org["short_name"] != "ฝ1" || user["must_change_password"] != false || raw["csrf_token"] == "" {
		t.Errorf("body: %s", res.Body)
	}
	if strings.Contains(res.Body.String(), res.cookie().Value) {
		t.Error("the session token must only travel in the cookie, not the body")
	}

	c := res.cookie()
	if c == nil || !c.HttpOnly || !c.Secure || c.SameSite != http.SameSiteLaxMode || c.Path != "/" || len(c.Value) != 43 ||
		!c.Expires.Equal(a.clock.t.Add(time.Hour)) {
		t.Errorf("cookie: %+v", c)
	}
	if res.Header().Get("Cache-Control") != "no-store" {
		t.Error("login response must not be cacheable")
	}
}

func TestLoginCookieSecureFlagFollowsConfig(t *testing.T) {
	a := newApp(t) // CookieSecure false (local development)
	res := a.do(req{method: "POST", path: "/api/v1/auth/login", body: `{"employee_id":"1001","password":"correct horse"}`})
	if res.cookie().Secure {
		t.Error("Secure set although disabled")
	}
}

func TestLoginFailures(t *testing.T) {
	a := newApp(t)
	login := func(body string) resp { return a.do(req{method: "POST", path: "/api/v1/auth/login", body: body}) }

	wrong := wantProblem(t, "wrong password", login(`{"employee_id":"1001","password":"nope nope"}`), 401, "UNAUTHENTICATED")
	unknown := wantProblem(t, "unknown employee", login(`{"employee_id":"7777","password":"nope nope"}`), 401, "UNAUTHENTICATED")
	if wrong.Title != unknown.Title || wrong.Detail != unknown.Detail {
		t.Error("wrong password and unknown employee must be indistinguishable")
	}

	p := wantProblem(t, "missing fields", login(`{}`), 400, "VALIDATION_FAILED")
	if len(p.Errors) != 2 {
		t.Errorf("errors: %+v", p.Errors)
	}
	wantProblem(t, "unknown field", login(`{"employee_id":"1","password":"x","admin":true}`), 400, "VALIDATION_FAILED")
	wantProblem(t, "not json", login(`nope`), 400, "VALIDATION_FAILED")
	wantProblem(t, "two objects", login(`{"employee_id":"1","password":"x"}{}`), 400, "VALIDATION_FAILED")
	wantProblem(t, "form post (login CSRF)", a.do(req{method: "POST", path: "/api/v1/auth/login",
		body: "employee_id=1001&password=correct+horse", ctype: "application/x-www-form-urlencoded"}), 400, "VALIDATION_FAILED")
	// a cross-site <form enctype="text/plain"> can send a body that is valid JSON; the content type gives it away
	wantProblem(t, "valid JSON but text/plain (cross-site simple request)", a.do(req{method: "POST", path: "/api/v1/auth/login",
		body: `{"employee_id":"1001","password":"correct horse"}`, ctype: "text/plain"}), 400, "VALIDATION_FAILED")
	wantProblem(t, "valid JSON but no content type header", a.do(req{method: "POST", path: "/api/v1/auth/login",
		body: `{"employee_id":"1001","password":"correct horse"}`, ctype: " "}), 400, "VALIDATION_FAILED")
	wantProblem(t, "huge body", login(`{"employee_id":"1","password":"`+strings.Repeat("a", maxBody)+`"}`), 400, "VALIDATION_FAILED")
}

func TestLoginRateLimitedResponse(t *testing.T) {
	a := newApp(t)
	for i := 0; i < 10; i++ {
		a.do(req{method: "POST", path: "/api/v1/auth/login", body: `{"employee_id":"1001","password":"wrong-wrong"}`})
	}
	res := a.do(req{method: "POST", path: "/api/v1/auth/login", body: `{"employee_id":"1001","password":"correct horse"}`})
	wantProblem(t, "locked", res, 429, "RATE_LIMITED")
	if ra := res.Header().Get("Retry-After"); ra != "900" {
		t.Errorf("Retry-After = %q, want 900", ra)
	}
	if res.cookie() != nil {
		t.Error("a limited login must not set a cookie")
	}
}

func TestMeAndSessionRules(t *testing.T) {
	a := newApp(t)
	wantProblem(t, "no cookie", a.do(req{method: "GET", path: "/api/v1/auth/me"}), 401, "UNAUTHENTICATED")
	wantProblem(t, "garbage cookie", a.do(req{method: "GET", path: "/api/v1/auth/me", cookie: "garbage"}), 401, "UNAUTHENTICATED")
	wantProblem(t, "well-formed but unknown token", a.do(req{method: "GET", path: "/api/v1/auth/me", cookie: strings.Repeat("A", 43)}), 401, "UNAUTHENTICATED")

	s := a.login("1001", "correct horse")
	res := a.do(req{method: "GET", path: "/api/v1/auth/me", cookie: s.token})
	var me meJSON
	_ = json.Unmarshal(res.Body.Bytes(), &me)
	if res.Code != 200 || me.CSRFToken != s.csrf || me.User.EmployeeID != "1001" {
		t.Errorf("me: %d %s", res.Code, res.Body)
	}

	a.clock.t = a.clock.t.Add(time.Hour)
	wantProblem(t, "expired", a.do(req{method: "GET", path: "/api/v1/auth/me", cookie: s.token}), 401, "UNAUTHENTICATED")
}

func TestCSRFAndLogout(t *testing.T) {
	a := newApp(t)
	s := a.login("1001", "correct horse")
	logout := func(csrf string) resp {
		return a.do(req{method: "POST", path: "/api/v1/auth/logout", cookie: s.token, csrf: csrf})
	}
	wantProblem(t, "no csrf header", logout(""), 403, "CSRF_INVALID")
	wantProblem(t, "wrong csrf header", logout("x"+s.csrf), 403, "CSRF_INVALID")
	other := a.login("9000", "admin password")
	wantProblem(t, "someone else's csrf token", logout(other.csrf), 403, "CSRF_INVALID")
	if res := a.do(req{method: "GET", path: "/api/v1/auth/me", cookie: s.token}); res.Code != 200 {
		t.Fatal("rejected logouts ended the session")
	}

	res := logout(s.csrf)
	if res.Code != 204 {
		t.Fatalf("logout: %d %s", res.Code, res.Body)
	}
	if c := res.cookie(); c == nil || c.MaxAge >= 0 || c.Value != "" {
		t.Errorf("cookie not cleared: %+v", c)
	}
	wantProblem(t, "after logout", a.do(req{method: "GET", path: "/api/v1/auth/me", cookie: s.token}), 401, "UNAUTHENTICATED")
	wantProblem(t, "logout without a session", a.do(req{method: "POST", path: "/api/v1/auth/logout", csrf: s.csrf}), 401, "UNAUTHENTICATED")
}

func TestMustChangePasswordGate(t *testing.T) {
	a := newApp(t)
	s := a.login("3003", "first password")
	if !s.me.User.MustChangePassword {
		t.Fatal("flag not reported")
	}
	if res := a.do(req{method: "GET", path: "/api/v1/auth/me", cookie: s.token}); res.Code != 200 {
		t.Errorf("me must work: %d", res.Code)
	}
	wantProblem(t, "any other route", a.do(s.post("/api/v1/users/u1/reset-password", `{"new_password":"whatever123"}`)), 403, "PASSWORD_CHANGE_REQUIRED")

	if res := a.do(s.post("/api/v1/auth/change-password", `{"current_password":"first password","new_password":"my own password"}`)); res.Code != 204 {
		t.Fatalf("change: %d %s", res.Code, res.Body)
	}
	if res := a.do(req{method: "GET", path: "/api/v1/auth/me", cookie: s.token}); res.Code != 200 {
		t.Error("session must survive the change")
	}
	var me meJSON
	_ = json.Unmarshal(a.do(req{method: "GET", path: "/api/v1/auth/me", cookie: s.token}).Body.Bytes(), &me)
	if me.User.MustChangePassword {
		t.Error("flag still set")
	}
}

func TestChangePassword(t *testing.T) {
	a := newApp(t)
	s := a.login("1001", "correct horse")
	change := func(body string) resp { return a.do(s.post("/api/v1/auth/change-password", body)) }

	wantProblem(t, "wrong current password", change(`{"current_password":"nope nope","new_password":"brand new pass"}`), 403, "FORBIDDEN")
	p := wantProblem(t, "weak new password", change(`{"current_password":"correct horse","new_password":"short"}`), 400, "VALIDATION_FAILED")
	if len(p.Errors) != 1 || p.Errors[0].Field != "new_password" {
		t.Errorf("errors: %+v", p.Errors)
	}
	wantProblem(t, "unknown field", change(`{"current_password":"correct horse","new_password":"brand new pass","x":1}`), 400, "VALIDATION_FAILED")
	if res := change(`{"current_password":"correct horse","new_password":"brand new pass"}`); res.Code != 204 {
		t.Fatalf("%d %s", res.Code, res.Body)
	}
	a.login("1001", "brand new pass")
}

func TestResetPassword(t *testing.T) {
	a := newApp(t)
	user, admin := a.login("1001", "correct horse"), a.login("9000", "admin password")

	wantProblem(t, "non-admin", a.do(user.post("/api/v1/users/adm/reset-password", `{"new_password":"temporary-pass"}`)), 403, "FORBIDDEN")
	wantProblem(t, "unknown user", a.do(admin.post("/api/v1/users/nobody/reset-password", `{"new_password":"temporary-pass"}`)), 404, "NOT_FOUND")
	wantProblem(t, "weak", a.do(admin.post("/api/v1/users/u1/reset-password", `{"new_password":"x"}`)), 400, "VALIDATION_FAILED")
	wantProblem(t, "no csrf", a.do(req{method: "POST", path: "/api/v1/users/u1/reset-password", cookie: admin.token, body: `{"new_password":"temporary-pass"}`}), 403, "CSRF_INVALID")

	if res := a.do(admin.post("/api/v1/users/u1/reset-password", `{"new_password":"temporary-pass"}`)); res.Code != 204 {
		t.Fatalf("%d %s", res.Code, res.Body)
	}
	wantProblem(t, "victim's old session", a.do(req{method: "GET", path: "/api/v1/auth/me", cookie: user.token}), 401, "UNAUTHENTICATED")
	if !a.login("1001", "temporary-pass").me.User.MustChangePassword {
		t.Error("temporary password must force a change")
	}
}

func TestClientIP(t *testing.T) {
	mk := func(remote, xff string) *http.Request {
		r := httptest.NewRequest("GET", "/", nil)
		r.RemoteAddr = remote
		if xff != "" {
			r.Header.Set("X-Forwarded-For", xff)
		}
		return r
	}
	for _, tc := range []struct {
		name string
		r    *http.Request
		hops int
		want string
	}{
		{"no proxies: peer address, header ignored", mk("10.0.0.5:4000", "1.2.3.4"), 0, "10.0.0.5"},
		{"cloudfront + alb", mk("10.0.0.5:4000", "203.0.113.7, 130.176.1.1"), 2, "203.0.113.7"},
		{"client-forged entries on the left are ignored", mk("10.0.0.5:4000", "6.6.6.6, 203.0.113.7, 130.176.1.1"), 2, "203.0.113.7"},
		{"header shorter than hops: fall back", mk("10.0.0.5:4000", "203.0.113.7"), 2, "10.0.0.5"},
		{"garbage in header: fall back", mk("10.0.0.5:4000", "not-an-ip, 130.176.1.1"), 2, "10.0.0.5"},
		{"no header", mk("10.0.0.5:4000", ""), 2, "10.0.0.5"},
		{"ipv6 peer", mk("[2001:db8::1]:4000", ""), 0, "2001:db8::1"},
	} {
		if got := clientIP(tc.r, tc.hops); got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestAuthRoutesAbsentWithoutAuth(t *testing.T) {
	h := NewHandler(Deps{Logger: quiet})
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/api/v1/auth/me", nil))
	if rec.Code != http.StatusNotFound {
		t.Errorf("%d", rec.Code)
	}
}

func TestClassify(t *testing.T) {
	tests := []struct {
		err    error
		status int
		code   string
	}{
		{&booking.ValidationError{Fields: []booking.FieldError{{Field: "x", Message: "bad"}}}, 400, "VALIDATION_FAILED"},
		{auth.ErrPasswordPolicy, 400, "VALIDATION_FAILED"},
		{auth.ErrUnauthenticated, 401, "UNAUTHENTICATED"},
		{auth.ErrInvalidCredentials, 401, "UNAUTHENTICATED"},
		{auth.ErrPasswordChangeRequired, 403, "PASSWORD_CHANGE_REQUIRED"},
		{auth.ErrWrongPassword, 403, "FORBIDDEN"},
		{auth.ErrForbidden, 403, "FORBIDDEN"},
		{booking.ErrForbidden, 403, "FORBIDDEN"},
		{auth.ErrNotFound, 404, "NOT_FOUND"},
		{booking.ErrNotFound, 404, "NOT_FOUND"},
		{&auth.RateLimitedError{RetryAfter: time.Minute}, 429, "RATE_LIMITED"},
		{booking.ErrSelfApproval, 422, "SELF_APPROVAL"},
		{booking.ErrBookingTooSoon, 422, "BOOKING_TOO_SOON"},
		{booking.ErrStartInPast, 422, "START_IN_PAST"},
		{booking.ErrSeatsExceeded, 422, "SEATS_EXCEEDED"},
		{booking.ErrVehicleUnavailable, 422, "VEHICLE_UNAVAILABLE"},
		{booking.ErrKMStartReasonRequired, 422, "KM_START_REASON_REQUIRED"},
		{booking.ErrVersionConflict, 409, "VERSION_CONFLICT"},
		{booking.ErrIllegalTransition, 409, "ILLEGAL_TRANSITION"},
		{booking.ErrResourceConflict, 409, "RESOURCE_CONFLICT"},
		{errors.New("pq: connection refused to 10.0.0.3"), 500, "INTERNAL"},
	}
	for _, tc := range tests {
		wrapped := errors.Join(errors.New("context"), tc.err) // errors.Is must see through wrapping
		p := classify(wrapped)
		if p.Status != tc.status || p.Code != tc.code {
			t.Errorf("%v: got %d %s, want %d %s", tc.err, p.Status, p.Code, tc.status, tc.code)
		}
		if p.Code == "INTERNAL" && (!p.internal || strings.Contains(p.Title+p.Detail, "10.0.0.3")) {
			t.Error("internal errors must be flagged for logging and must not leak details")
		}
	}
}

// compile-time proof that the real service satisfies the HTTP layer's interface
var _ Authenticator = (*auth.Service)(nil)
var _ = context.Background
