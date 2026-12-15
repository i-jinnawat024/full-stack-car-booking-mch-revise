// Package httpapi is the HTTP adapter: it turns requests into calls on domain
// services and domain errors into responses. No business rules live here.
//
// For now it is stdlib-only (net/http, Go 1.22+ method/path routing). When the
// OpenAPI codegen is added, the handlers will implement the generated interface.
package httpapi

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"time"
)

// Pinger is implemented by the database pool; nil means "no dependency to check".
type Pinger interface {
	Ping(ctx context.Context) error
}

type Deps struct {
	Logger *slog.Logger
	DB     Pinger
	Auth   Authenticator // nil = auth routes are not served

	// Booking routes are served when Auth, Commands and Queries are all set.
	Commands BookingCommands
	Queries  BookingQueries

	// Admin screens. Each is served when Auth and its service are set.
	Fleet    FleetAPI
	People   PeopleAPI
	Settings SettingsAPI

	CookieSecure bool // set the Secure flag on the session cookie (always true outside local dev)
	ProxyHops    int  // trusted proxies appending to X-Forwarded-For (CloudFront + ALB = 2; 0 = none)
}

type server struct {
	logger       *slog.Logger
	db           Pinger
	auth         Authenticator
	commands     BookingCommands
	queries      BookingQueries
	fleet        FleetAPI
	people       PeopleAPI
	settings     SettingsAPI
	cookieSecure bool
	proxyHops    int
}

// NewHandler builds the full handler tree. All routes live under /api/v1,
// matching `servers.url` in openapi.yaml and the CloudFront /api/* behaviour.
func NewHandler(d Deps) http.Handler {
	if d.Logger == nil {
		d.Logger = slog.Default()
	}
	s := &server{
		logger: d.Logger, db: d.DB, auth: d.Auth, commands: d.Commands, queries: d.Queries, fleet: d.Fleet, people: d.People, settings: d.Settings,
		cookieSecure: d.CookieSecure, proxyHops: d.ProxyHops,
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/healthz", s.health)
	if s.auth != nil {
		s.registerAuthRoutes(mux)
		if s.commands != nil && s.queries != nil {
			s.registerBookingRoutes(mux)
		}
		if s.fleet != nil {
			s.registerFleetRoutes(mux)
		}
		if s.people != nil {
			s.registerPeopleRoutes(mux)
		}
		if s.settings != nil {
			s.registerSettingsRoutes(mux)
		}
	}
	return recoverPanic(d.Logger, noStore(mux))
}

func (s *server) health(w http.ResponseWriter, r *http.Request) {
	if s.db != nil {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		if err := s.db.Ping(ctx); err != nil {
			s.logger.Error("health check: database unreachable", "err", err)
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{"status": "unavailable"})
			return
		}
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// noStore keeps API responses (which are per-user) out of shared caches.
func noStore(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		next.ServeHTTP(w, r)
	})
}

// recoverPanic turns a panic in a handler into a 500 instead of a dropped connection.
func recoverPanic(log *slog.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if rec := recover(); rec != nil {
				log.Error("panic in handler", "panic", rec, "method", r.Method, "path", r.URL.Path)
				writeProblem(w, func() problem {
					p := newProblem(http.StatusInternalServerError, "INTERNAL", "Internal error")
					return p
				}())
			}
		}()
		next.ServeHTTP(w, r)
	})
}
