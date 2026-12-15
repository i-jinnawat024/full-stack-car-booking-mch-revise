// Package store is the Postgres adapter for the booking package: it implements
// booking.Store, booking.Tx and booking.Directory with hand-written pgx queries.
//
// Conventions
//   - uuid columns are cast to/from text in SQL (id::text, $1::uuid), so the
//     domain can keep plain string IDs and pgx needs no custom type handling.
//   - distances are numeric(10,2) in the DB and booking.Odometer (hundredths) in
//     Go; the conversion happens in SQL (x*100)::bigint and ($n::bigint / 100.0).
//   - an empty string / zero time in Go is stored as NULL for nullable columns.
package store

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"carbooking/internal/booking"
)

var (
	_ booking.Store     = (*Store)(nil)
	_ booking.Directory = (*Store)(nil)
)

// Postgres SQLSTATE codes we translate into domain errors.
const (
	codeExclusionViolation = "23P01" // vehicle or driver double-booked (ex_*_no_overlap)
	codeInvalidText        = "22P02" // e.g. "abc" is not a uuid
)

type Store struct{ pool *pgxpool.Pool }

func New(pool *pgxpool.Pool) *Store { return &Store{pool: pool} }

// Ping lets the HTTP health check verify database connectivity.
func (s *Store) Ping(ctx context.Context) error { return s.pool.Ping(ctx) }

// InTx runs fn in one READ COMMITTED transaction: commit if fn returns nil,
// roll back otherwise.
func (s *Store) InTx(ctx context.Context, fn func(booking.Tx) error) error {
	return pgx.BeginTxFunc(ctx, s.pool, pgx.TxOptions{}, func(tx pgx.Tx) error {
		return fn(&txn{tx: tx})
	})
}

// mapErr translates driver errors into domain errors. Anything else is wrapped
// with context and left for the caller to treat as an internal error.
func mapErr(op string, err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return booking.ErrNotFound
	}
	var pg *pgconn.PgError
	if errors.As(err, &pg) {
		switch pg.Code {
		case codeExclusionViolation:
			return booking.ErrResourceConflict
		case codeInvalidText:
			return booking.ErrNotFound
		}
	}
	return fmt.Errorf("store: %s: %w", op, err)
}

// nullable helpers: "" and the zero time become NULL.
func nullStr(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func strOrEmpty(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}
