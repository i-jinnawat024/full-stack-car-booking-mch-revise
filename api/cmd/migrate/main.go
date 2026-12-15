// Command migrate applies the embedded SQL migrations.
//
//	DATABASE_URL=postgres://... migrate up       # apply what is pending
//	DATABASE_URL=postgres://... migrate status   # list applied / pending, change nothing
//
// The API never migrates on start: with several tasks starting together, and a
// bad migration, "the app is down" and "the schema is half-done" must not be the
// same event. Run `migrate up` as a one-off task (ECS RunTask with the same image
// and command override `/migrate up`) before rolling out the new API version.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"carbooking/db"
	"carbooking/internal/migrate"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, os.Args[1:], os.Getenv, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string, getenv func(string) string, out io.Writer) error {
	if len(args) != 1 || (args[0] != "up" && args[0] != "status") {
		return errors.New("usage: migrate up | migrate status   (DATABASE_URL in the environment)")
	}
	url := getenv("DATABASE_URL")
	if url == "" {
		return errors.New("DATABASE_URL is required")
	}
	migrations, err := migrate.Load(db.Migrations, "migrations")
	if err != nil {
		return err
	}
	cctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	pool, err := pgxpool.New(cctx, url)
	if err != nil {
		return fmt.Errorf("connect: %w", err)
	}
	defer pool.Close()
	if err := pool.Ping(cctx); err != nil {
		return fmt.Errorf("connect: %w", err)
	}

	if args[0] == "status" {
		states, err := migrate.Status(ctx, pool, migrations)
		if err != nil {
			return err
		}
		for _, s := range states {
			if s.Applied {
				fmt.Fprintf(out, "applied  %04d_%s  %s\n", s.Version, s.Name, s.AppliedAt.UTC().Format(time.RFC3339))
			} else {
				fmt.Fprintf(out, "pending  %04d_%s\n", s.Version, s.Name)
			}
		}
		return nil
	}
	applied, err := migrate.Up(ctx, pool, migrations)
	for _, m := range applied {
		fmt.Fprintf(out, "applied  %04d_%s\n", m.Version, m.Name)
	}
	if err != nil {
		return err
	}
	if len(applied) == 0 {
		fmt.Fprintln(out, "up to date")
	}
	return nil
}
