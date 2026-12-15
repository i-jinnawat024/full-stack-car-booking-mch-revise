// Package migrate applies the ordered SQL files in db/migrations to a database.
//
// Rules (docs/adr/0007):
//   - files are named NNNN_snake_case.sql, numbered 1, 2, 3 … without gaps;
//   - a file runs once, in its own transaction, and is recorded in
//     schema_migrations with a checksum of its content;
//   - an applied file must never be edited: the checksum no longer matches and Up
//     refuses to continue (write a new file instead);
//   - there are no "down" files: a bad migration is fixed by a new one (or a
//     restore); rolling back data-changing DDL by script is not something to trust;
//   - one runner at a time: a Postgres advisory lock makes a second Up wait, so two
//     ECS tasks started together cannot both apply the same file.
//
// Because each file is one transaction, statements Postgres refuses inside a
// transaction (CREATE INDEX CONCURRENTLY, ALTER TYPE ... ADD VALUE used in the same
// file) need a file of their own that is written to avoid them; see the ADR.
package migrate

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// lockKey is the advisory-lock id ("carbook" in ASCII, truncated to int64).
const lockKey int64 = 0x63617262_6f6f6b

var fileRE = regexp.MustCompile(`^([0-9]{4})_([a-z0-9]+(?:_[a-z0-9]+)*)\.sql$`)

type Migration struct {
	Version  int
	Name     string
	SQL      string
	Checksum string // sha256 of SQL, hex
}

// Load reads dir of fsys. A stray file, a bad name, a duplicate or a gap in the
// numbering is an error: a typo must not silently skip a migration.
func Load(fsys fs.FS, dir string) ([]Migration, error) {
	entries, err := fs.ReadDir(fsys, dir)
	if err != nil {
		return nil, fmt.Errorf("migrate: read %s: %w", dir, err)
	}
	var out []Migration
	for _, e := range entries {
		if e.IsDir() {
			return nil, fmt.Errorf("migrate: unexpected directory %q", e.Name())
		}
		m := fileRE.FindStringSubmatch(e.Name())
		if m == nil {
			return nil, fmt.Errorf("migrate: %q is not named NNNN_name.sql", e.Name())
		}
		b, err := fs.ReadFile(fsys, dir+"/"+e.Name())
		if err != nil {
			return nil, fmt.Errorf("migrate: %w", err)
		}
		if strings.TrimSpace(string(b)) == "" {
			return nil, fmt.Errorf("migrate: %q is empty", e.Name())
		}
		v, _ := strconv.Atoi(m[1])
		sum := sha256.Sum256(b)
		out = append(out, Migration{Version: v, Name: m[2], SQL: string(b), Checksum: hex.EncodeToString(sum[:])})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Version < out[j].Version })
	for i, m := range out {
		switch want := i + 1; {
		case m.Version == want:
		case i > 0 && m.Version == out[i-1].Version:
			return nil, fmt.Errorf("migrate: version %04d appears twice (%s, %s)", m.Version, out[i-1].Name, m.Name)
		default:
			return nil, fmt.Errorf("migrate: expected version %04d, found %04d_%s (numbering must be 1, 2, 3 … with no gaps)", want, m.Version, m.Name)
		}
	}
	return out, nil
}

// State describes one migration against one database.
type State struct {
	Migration
	Applied   bool
	AppliedAt time.Time
}

const createTable = `CREATE TABLE IF NOT EXISTS schema_migrations (
	version    integer PRIMARY KEY CHECK (version > 0),
	name       text        NOT NULL,
	checksum   text        NOT NULL,
	applied_at timestamptz NOT NULL DEFAULT now()
)`

// Up applies every pending migration in order and returns the ones it applied.
// It fails before changing anything if the database disagrees with the files:
// an applied file whose content or name changed, or a database that is ahead of
// the code (an older binary must not run against a newer schema unnoticed).
func Up(ctx context.Context, pool *pgxpool.Pool, migrations []Migration) ([]Migration, error) {
	conn, err := pool.Acquire(ctx)
	if err != nil {
		return nil, fmt.Errorf("migrate: connect: %w", err)
	}
	defer conn.Release()
	if _, err := conn.Exec(ctx, `SELECT pg_advisory_lock($1)`, lockKey); err != nil {
		return nil, fmt.Errorf("migrate: lock: %w", err)
	}
	defer func() {
		// the lock belongs to the session; unlock with a fresh context so a cancelled
		// ctx cannot leave it held on a pooled connection
		uctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		_, _ = conn.Exec(uctx, `SELECT pg_advisory_unlock($1)`, lockKey)
	}()
	if _, err := conn.Exec(ctx, createTable); err != nil {
		return nil, fmt.Errorf("migrate: create schema_migrations: %w", err)
	}
	states, err := states(ctx, conn, migrations)
	if err != nil {
		return nil, err
	}
	var applied []Migration
	for _, s := range states {
		if s.Applied {
			continue
		}
		if err := apply(ctx, conn, s.Migration); err != nil {
			return applied, err
		}
		applied = append(applied, s.Migration)
	}
	return applied, nil
}

// Status reports every migration and whether this database has it, with the same
// consistency checks as Up, and without changing anything (it never creates
// schema_migrations: a database that was never migrated shows everything pending).
func Status(ctx context.Context, pool *pgxpool.Pool, migrations []Migration) ([]State, error) {
	conn, err := pool.Acquire(ctx)
	if err != nil {
		return nil, fmt.Errorf("migrate: connect: %w", err)
	}
	defer conn.Release()
	var exists bool
	if err := conn.QueryRow(ctx, `SELECT to_regclass('schema_migrations') IS NOT NULL`).Scan(&exists); err != nil {
		return nil, fmt.Errorf("migrate: %w", err)
	}
	if !exists {
		out := make([]State, len(migrations))
		for i, m := range migrations {
			out[i] = State{Migration: m}
		}
		return out, nil
	}
	return states(ctx, conn, migrations)
}

type querier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

func states(ctx context.Context, q querier, migrations []Migration) ([]State, error) {
	rows, err := q.Query(ctx, `SELECT version, name, checksum, applied_at FROM schema_migrations ORDER BY version`)
	if err != nil {
		return nil, fmt.Errorf("migrate: read schema_migrations: %w", err)
	}
	type rec struct {
		name, sum string
		at        time.Time
	}
	have := map[int]rec{}
	for rows.Next() {
		var v int
		var r rec
		if err := rows.Scan(&v, &r.name, &r.sum, &r.at); err != nil {
			rows.Close()
			return nil, fmt.Errorf("migrate: %w", err)
		}
		have[v] = r
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("migrate: %w", err)
	}
	known := map[int]bool{}
	out := make([]State, len(migrations))
	for i, m := range migrations {
		known[m.Version] = true
		out[i] = State{Migration: m}
		r, ok := have[m.Version]
		if !ok {
			continue
		}
		if r.name != m.Name || r.sum != m.Checksum {
			return nil, fmt.Errorf("migrate: %04d_%s was changed after it was applied (recorded %04d_%s, checksum %.12s…; file checksum %.12s…): never edit an applied migration, add a new one", m.Version, m.Name, m.Version, r.name, r.sum, m.Checksum)
		}
		out[i].Applied, out[i].AppliedAt = true, r.at
	}
	var ahead []int
	for v := range have {
		if !known[v] {
			ahead = append(ahead, v)
		}
	}
	if len(ahead) > 0 {
		sort.Ints(ahead)
		return nil, fmt.Errorf("migrate: the database has migration(s) %v that this build does not contain: it is older than the database; deploy the newer build instead", ahead)
	}
	// an applied migration must not follow a pending one: that is a database somebody edited by hand
	seenPending := false
	for _, s := range out {
		if !s.Applied {
			seenPending = true
		} else if seenPending {
			return nil, errors.New("migrate: schema_migrations has a gap (a later migration is applied while an earlier one is not)")
		}
	}
	return out, nil
}

func apply(ctx context.Context, conn *pgxpool.Conn, m Migration) error {
	tx, err := conn.Begin(ctx)
	if err != nil {
		return fmt.Errorf("migrate: %04d_%s: %w", m.Version, m.Name, err)
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()
	// no arguments: pgx sends the text as is (simple protocol), so a file may hold many statements
	if _, err := tx.Exec(ctx, m.SQL); err != nil {
		return fmt.Errorf("migrate: %04d_%s failed (nothing from this file was kept): %w", m.Version, m.Name, err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO schema_migrations (version, name, checksum) VALUES ($1, $2, $3)`, m.Version, m.Name, m.Checksum); err != nil {
		return fmt.Errorf("migrate: record %04d_%s: %w", m.Version, m.Name, err)
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("migrate: commit %04d_%s: %w", m.Version, m.Name, err)
	}
	return nil
}
