package httpapi

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type pinger struct{ err error }

func (p pinger) Ping(context.Context) error { return p.err }

var quiet = slog.New(slog.NewTextHandler(io.Discard, nil))

func get(h http.Handler, method, path string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(method, path, nil))
	return rec
}

func TestHealthz(t *testing.T) {
	tests := []struct {
		name string
		db   Pinger
		want int
		body string
	}{
		{"no database configured", nil, 200, `"ok"`},
		{"database up", pinger{}, 200, `"ok"`},
		{"database down", pinger{errors.New("boom")}, 503, `"unavailable"`},
	}
	for _, tc := range tests {
		rec := get(NewHandler(Deps{Logger: quiet, DB: tc.db}), "GET", "/api/v1/healthz")
		if rec.Code != tc.want || !strings.Contains(rec.Body.String(), tc.body) {
			t.Errorf("%s: %d %s", tc.name, rec.Code, rec.Body)
		}
		if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
			t.Errorf("%s: content-type %q", tc.name, ct)
		}
	}
}

func TestRoutingBasics(t *testing.T) {
	h := NewHandler(Deps{Logger: quiet})
	if rec := get(h, "POST", "/api/v1/healthz"); rec.Code != http.StatusMethodNotAllowed {
		t.Errorf("POST healthz: %d", rec.Code)
	}
	if rec := get(h, "GET", "/healthz"); rec.Code != http.StatusNotFound {
		t.Errorf("unprefixed path: %d", rec.Code)
	}
}

func TestRecoverPanic(t *testing.T) {
	h := recoverPanic(quiet, http.HandlerFunc(func(http.ResponseWriter, *http.Request) { panic("kaboom") }))
	if rec := get(h, "GET", "/x"); rec.Code != http.StatusInternalServerError {
		t.Errorf("status %d", rec.Code)
	}
}
