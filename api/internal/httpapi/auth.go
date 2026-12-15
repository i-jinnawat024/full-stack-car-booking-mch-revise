package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"reflect"
	"strings"
	"time"

	"carbooking/internal/auth"
)

// Authenticator is what the HTTP layer needs from the auth package.
type Authenticator interface {
	Login(ctx context.Context, in auth.LoginInput) (auth.Session, error)
	Authenticate(ctx context.Context, token string) (auth.Session, error)
	Logout(ctx context.Context, sess auth.Session) error
	ChangePassword(ctx context.Context, sess auth.Session, current, next string) error
	ResetPassword(ctx context.Context, by auth.Principal, userID, newPassword string) error
}

const (
	cookieName = "session"
	csrfHeader = "X-CSRF-Token"
	maxBody    = 64 << 10
)

type authedHandler func(w http.ResponseWriter, r *http.Request, sess auth.Session)

// authed wraps a handler that needs a logged-in user: it resolves the cookie,
// enforces the CSRF header on unsafe methods, and refuses everything except
// the password-change routes while the user must change their password.
func (s *server) authed(h authedHandler) http.HandlerFunc { return s.authedWith(h, false) }

func (s *server) authedAllowingPasswordChange(h authedHandler) http.HandlerFunc {
	return s.authedWith(h, true)
}

func (s *server) authedWith(h authedHandler, allowMustChange bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		c, err := r.Cookie(cookieName)
		if err != nil {
			s.fail(w, r, auth.ErrUnauthenticated)
			return
		}
		sess, err := s.auth.Authenticate(r.Context(), c.Value)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		switch r.Method {
		case http.MethodGet, http.MethodHead, http.MethodOptions:
		default:
			if !auth.CSRFValid(sess.Token, r.Header.Get(csrfHeader)) {
				writeProblem(w, newProblem(http.StatusForbidden, "CSRF_INVALID", "Missing or invalid CSRF token"))
				return
			}
		}
		if sess.Account.MustChangePassword && !allowMustChange {
			s.fail(w, r, auth.ErrPasswordChangeRequired)
			return
		}
		h(w, r, sess)
	}
}

func (s *server) setSessionCookie(w http.ResponseWriter, sess auth.Session) {
	http.SetCookie(w, &http.Cookie{
		Name: cookieName, Value: sess.Token, Path: "/", Expires: sess.ExpiresAt,
		HttpOnly: true, Secure: s.cookieSecure, SameSite: http.SameSiteLaxMode,
	})
}

func (s *server) clearSessionCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name: cookieName, Value: "", Path: "/", MaxAge: -1,
		HttpOnly: true, Secure: s.cookieSecure, SameSite: http.SameSiteLaxMode,
	})
}

// clientIP identifies the caller for the login limiter. Behind proxies the
// peer address is the proxy, so it uses X-Forwarded-For: `hops` is the number
// of trusted proxies that append to it (CloudFront and the ALB = 2), and the
// address `hops` entries from the right is the client. Anything to its left is
// attacker-controlled and ignored. hops = 0 trusts no header.
func clientIP(r *http.Request, hops int) string {
	if hops > 0 {
		parts := strings.Split(r.Header.Get("X-Forwarded-For"), ",")
		if len(parts) >= hops {
			if ip := strings.TrimSpace(parts[len(parts)-hops]); net.ParseIP(ip) != nil {
				return ip
			}
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// decodeJSON reads one JSON object, strictly: bounded size, JSON content type,
// no unknown fields, nothing after the object. Errors are client mistakes
// (400) and say what was wrong without echoing the body.
func decodeJSON(w http.ResponseWriter, r *http.Request, dst any) error {
	if ct := r.Header.Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		return &decodeError{msg: "Content-Type must be application/json"}
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return describeDecodeError(err)
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return &decodeError{msg: "body must contain a single JSON object"}
	}
	return nil
}

func describeDecodeError(err error) error {
	var (
		ute *json.UnmarshalTypeError
		ie  *inputError
		pe  *time.ParseError
		mbe *http.MaxBytesError
	)
	switch {
	case errors.As(err, &mbe):
		return &decodeError{msg: "request body is too large"}
	case errors.As(err, &ute):
		field := ute.Field
		if field == "" {
			field = "(body)"
		}
		return &decodeError{msg: "a field has the wrong type", fields: []fieldError{{Field: field, Message: "must be a " + jsonKind(ute.Type)}}}
	case errors.As(err, &ie):
		return &decodeError{msg: ie.msg}
	case errors.As(err, &pe):
		return &decodeError{msg: "timestamps must be RFC 3339 with a UTC offset, e.g. 2026-12-20T09:00:00+07:00"}
	case strings.HasPrefix(err.Error(), "json: unknown field"):
		return &decodeError{msg: err.Error()} // names the client's own field
	}
	return &decodeError{msg: "body is not valid JSON for this endpoint"}
}

func jsonKind(t reflect.Type) string {
	if t == nil {
		return "valid value"
	}
	switch t.Kind() {
	case reflect.String:
		return "string"
	case reflect.Bool:
		return "boolean"
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return "whole number"
	case reflect.Float32, reflect.Float64:
		return "number"
	case reflect.Slice, reflect.Array:
		return "list"
	case reflect.Struct, reflect.Map:
		return "object"
	}
	return "valid value"
}

type decodeError struct {
	msg    string
	fields []fieldError
}

func (e *decodeError) Error() string { return e.msg }

// inputError is returned by the custom JSON unmarshalers (e.g. odometerIn).
type inputError struct{ msg string }

func (e *inputError) Error() string { return e.msg }

func badRequest(msg string, fields ...fieldError) problem {
	p := newProblem(http.StatusBadRequest, "VALIDATION_FAILED", "Request is invalid")
	p.Detail, p.Errors = msg, fields
	return p
}

// fail writes the problem for err; unexpected errors are logged, never echoed.
func (s *server) fail(w http.ResponseWriter, r *http.Request, err error) {
	var de *decodeError
	var p problem
	if errors.As(err, &de) {
		p = badRequest(de.msg, de.fields...)
	} else {
		p = classify(err)
	}
	if p.internal {
		s.logger.Error("request failed", "err", err, "method", r.Method, "path", r.URL.Path)
	}
	writeProblem(w, p)
}

// ------------------------------------------------------------ handlers

type orgJSON struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	ShortName string `json:"short_name"`
}

type userJSON struct {
	ID                 string  `json:"id"`
	EmployeeID         string  `json:"employee_id"`
	FirstName          string  `json:"first_name"`
	LastName           string  `json:"last_name"`
	Organization       orgJSON `json:"organization"`
	Role               string  `json:"role"`
	MobileNumber       string  `json:"mobile_number"`
	Email              *string `json:"email"`
	IsActive           bool    `json:"is_active"`
	MustChangePassword bool    `json:"must_change_password"`
	CreatedAt          string  `json:"created_at"`
}

type meJSON struct {
	User      userJSON `json:"user"`
	CSRFToken string   `json:"csrf_token"`
}

func toMe(sess auth.Session) meJSON {
	a := sess.Account
	u := userJSON{
		ID: a.ID, EmployeeID: a.EmployeeID, FirstName: a.FirstName, LastName: a.LastName,
		Organization: orgJSON{ID: a.Org.ID, Name: a.Org.Name, ShortName: a.Org.ShortName},
		Role:         string(a.Role), MobileNumber: a.Mobile, IsActive: a.IsActive,
		MustChangePassword: a.MustChangePassword, CreatedAt: a.CreatedAt.UTC().Format("2006-01-02T15:04:05Z07:00"),
	}
	if a.Email != "" {
		u.Email = &a.Email
	}
	return meJSON{User: u, CSRFToken: sess.CSRF}
}

func (s *server) registerAuthRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/v1/auth/login", s.login)
	mux.HandleFunc("POST /api/v1/auth/logout", s.authedAllowingPasswordChange(s.logout))
	mux.HandleFunc("GET /api/v1/auth/me", s.authedAllowingPasswordChange(s.me))
	mux.HandleFunc("POST /api/v1/auth/change-password", s.authedAllowingPasswordChange(s.changePassword))
	mux.HandleFunc("POST /api/v1/users/{userId}/reset-password", s.authed(s.resetPassword))
}

func (s *server) login(w http.ResponseWriter, r *http.Request) {
	var in struct {
		EmployeeID string `json:"employee_id"`
		Password   string `json:"password"`
	}
	if err := decodeJSON(w, r, &in); err != nil {
		s.fail(w, r, err)
		return
	}
	var missing []fieldError
	if strings.TrimSpace(in.EmployeeID) == "" {
		missing = append(missing, fieldError{"employee_id", "required"})
	}
	if in.Password == "" {
		missing = append(missing, fieldError{"password", "required"})
	}
	if len(missing) > 0 {
		writeProblem(w, badRequest("", missing...))
		return
	}
	sess, err := s.auth.Login(r.Context(), auth.LoginInput{
		EmployeeID: in.EmployeeID, Password: in.Password, ClientKey: clientIP(r, s.proxyHops),
	})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.setSessionCookie(w, sess)
	writeJSON(w, http.StatusOK, toMe(sess))
}

func (s *server) logout(w http.ResponseWriter, r *http.Request, sess auth.Session) {
	if err := s.auth.Logout(r.Context(), sess); err != nil {
		s.fail(w, r, err)
		return
	}
	s.clearSessionCookie(w)
	w.WriteHeader(http.StatusNoContent)
}

func (s *server) me(w http.ResponseWriter, _ *http.Request, sess auth.Session) {
	writeJSON(w, http.StatusOK, toMe(sess))
}

func (s *server) changePassword(w http.ResponseWriter, r *http.Request, sess auth.Session) {
	var in struct {
		Current string `json:"current_password"`
		New     string `json:"new_password"`
	}
	if err := decodeJSON(w, r, &in); err != nil {
		s.fail(w, r, err)
		return
	}
	if err := s.auth.ChangePassword(r.Context(), sess, in.Current, in.New); err != nil {
		s.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *server) resetPassword(w http.ResponseWriter, r *http.Request, sess auth.Session) {
	var in struct {
		New string `json:"new_password"`
	}
	if err := decodeJSON(w, r, &in); err != nil {
		s.fail(w, r, err)
		return
	}
	if err := s.auth.ResetPassword(r.Context(), sess.Account.Principal(), r.PathValue("userId"), in.New); err != nil {
		s.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
