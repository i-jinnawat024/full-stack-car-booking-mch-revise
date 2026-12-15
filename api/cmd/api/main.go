// Command api is the car-booking HTTP server. main only wires things together:
// load config, build dependencies, serve, and shut down cleanly on SIGTERM
// (which is what ECS sends when it stops a task).
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"carbooking/internal/auth"
	"carbooking/internal/booking"
	"carbooking/internal/config"
	"carbooking/internal/fleet"
	"carbooking/internal/httpapi"
	"carbooking/internal/people"
	"carbooking/internal/platform/clock"
	"carbooking/internal/settings"
	"carbooking/internal/store"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "fatal:", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load(os.Getenv)
	if err != nil {
		return err
	}
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	pool, err := pgxpool.New(ctx, cfg.DatabaseURL) // connects lazily; /healthz reports reachability
	if err != nil {
		return fmt.Errorf("database config: %w", err)
	}
	defer pool.Close()
	db := store.New(pool)
	authSvc := auth.NewService(db, auth.DefaultHasher, clock.System{}, auth.Options{SessionTTL: cfg.SessionTTL})
	clk := clock.System{}
	bookings := booking.NewService(db, db, clk)
	queries := booking.NewQueries(db, db, clk)
	go purgeSessions(ctx, log, authSvc)

	srv := &http.Server{
		Addr: cfg.HTTPAddr,
		Handler: httpapi.NewHandler(httpapi.Deps{
			Logger: log, DB: db, Auth: authSvc, Commands: bookings, Queries: queries,
			Fleet: fleet.NewService(db.Fleet()), People: people.NewService(db.People(), auth.DefaultHasher),
			Settings:     settings.NewService(db),
			CookieSecure: cfg.CookieSecure, ProxyHops: cfg.ProxyHops,
		}),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	serveErr := make(chan error, 1)
	go func() {
		log.Info("listening", "addr", cfg.HTTPAddr)
		serveErr <- srv.ListenAndServe()
	}()

	select {
	case err := <-serveErr:
		return err // failed to start (e.g. port in use)
	case <-ctx.Done():
		log.Info("shutting down")
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("graceful shutdown: %w", err)
	}
	if err := <-serveErr; !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// purgeSessions deletes expired sessions once an hour until ctx ends.
func purgeSessions(ctx context.Context, log *slog.Logger, svc *auth.Service) {
	t := time.NewTicker(time.Hour)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if n, err := svc.PurgeExpired(ctx); err != nil {
				log.Error("purge expired sessions", "err", err)
			} else if n > 0 {
				log.Info("purged expired sessions", "count", n)
			}
		}
	}
}
