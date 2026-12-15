package httpapi

import (
	"context"
	"errors"
	"testing"

	"carbooking/internal/auth"
	"carbooking/internal/platform/apperr"
	"carbooking/internal/settings"
)

type stubSettings struct {
	val   settings.Booking
	err   error
	p     auth.Principal
	in    settings.Booking
	calls int
}

func (s *stubSettings) Booking(context.Context) (settings.Booking, error) { return s.val, s.err }
func (s *stubSettings) UpdateBooking(_ context.Context, p auth.Principal, b settings.Booking) (settings.Booking, error) {
	s.calls++
	s.p, s.in = p, b
	return b, s.err
}

func TestBookingSettingsEndpoints(t *testing.T) {
	st := &stubSettings{val: settings.Booking{MinLeadWorkingDays: 3}}
	a := newApp(t, func(d *Deps) { d.Settings = st })
	s := a.login("1001", "correct horse")
	do := func(method, body string) resp {
		return a.do(req{method: method, path: "/api/v1/settings/booking", body: body, cookie: s.token, csrf: s.csrf})
	}

	res := do("GET", "")
	if res.Code != 200 || res.Body.String() != "{\"min_lead\":{\"working_days\":3}}\n" {
		t.Errorf("get: %d %q", res.Code, res.Body)
	}
	st.val.MinLeadWorkingDays = 0 // zero is a real value, not "absent"
	if res := do("GET", ""); res.Body.String() != "{\"min_lead\":{\"working_days\":0}}\n" {
		t.Errorf("zero: %q", res.Body)
	}

	res = do("PUT", `{"min_lead":{"working_days":7}}`)
	if res.Code != 200 || st.in.MinLeadWorkingDays != 7 || st.p.UserID != "u1" || decodeMap(t, res)["min_lead"].(map[string]any)["working_days"] != 7.0 {
		t.Errorf("put: %d %s in=%+v p=%+v", res.Code, res.Body, st.in, st.p)
	}
	if do("PUT", `{"min_lead":{"working_days":0}}`); st.in.MinLeadWorkingDays != 0 || st.calls != 2 {
		t.Errorf("an explicit 0 must be stored: %+v calls=%d", st.in, st.calls)
	}

	n := st.calls
	for label, body := range map[string]string{
		"empty object":      `{}`,
		"min_lead null":     `{"min_lead":null}`,
		"empty min_lead":    `{"min_lead":{}}`,
		"working_days null": `{"min_lead":{"working_days":null}}`,
		"a string":          `{"min_lead":{"working_days":"2"}}`,
		"a fraction":        `{"min_lead":{"working_days":1.5}}`,
		"unknown inner key": `{"min_lead":{"working_days":2,"hours":3}}`,
		"unknown outer key": `{"min_lead":{"working_days":2},"max_lead":{"working_days":9}}`,
		"typo":              `{"min_lead":{"workingdays":2}}`,
		"not an object":     `[1]`,
		"empty body":        ``,
	} {
		wantProblem(t, label, do("PUT", body), 400, "VALIDATION_FAILED")
	}
	if st.calls != n {
		t.Error("an invalid body reached the service")
	}

	st.err = apperr.Invalid("min_lead.working_days", "must be between 0 and 365")
	p := wantProblem(t, "range", do("PUT", `{"min_lead":{"working_days":9999}}`), 400, "VALIDATION_FAILED")
	if len(p.Errors) != 1 || p.Errors[0].Field != "min_lead.working_days" {
		t.Errorf("%+v", p.Errors)
	}
	st.err = auth.ErrForbidden
	wantProblem(t, "not admin", do("PUT", `{"min_lead":{"working_days":2}}`), 403, "FORBIDDEN")
	st.err = errors.New("db down")
	wantProblem(t, "store failure", do("GET", ""), 500, "INTERNAL")
}

func TestBookingSettingsNeedSessionAndCSRF(t *testing.T) {
	a := newApp(t, func(d *Deps) { d.Settings = &stubSettings{} })
	wantProblem(t, "GET anon", a.do(req{method: "GET", path: "/api/v1/settings/booking"}), 401, "UNAUTHENTICATED")
	wantProblem(t, "PUT anon", a.do(req{method: "PUT", path: "/api/v1/settings/booking", body: `{}`}), 401, "UNAUTHENTICATED")
	s := a.login("1001", "correct horse")
	wantProblem(t, "PUT no csrf", a.do(req{method: "PUT", path: "/api/v1/settings/booking", body: `{"min_lead":{"working_days":1}}`, cookie: s.token}), 403, "CSRF_INVALID")
	forced := a.login("3003", "first password")
	wantProblem(t, "must change password", a.do(req{method: "GET", path: "/api/v1/settings/booking", cookie: forced.token}), 403, "PASSWORD_CHANGE_REQUIRED")
	bare := newApp(t)
	bs := bare.login("1001", "correct horse")
	if res := bare.do(req{method: "GET", path: "/api/v1/settings/booking", cookie: bs.token}); res.Code != 404 {
		t.Errorf("served without a service: %d", res.Code)
	}
}
