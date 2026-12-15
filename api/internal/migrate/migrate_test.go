package migrate

import (
	"context"
	"fmt"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"carbooking/db"
)

var (
	ctx   = context.Background()
	dbSeq atomic.Int64
)

// newPool returns a pool on a new empty database (dropped when the test ends).
func newPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL not set (run db/tests/store.sh)")
	}
	admin, err := pgx.Connect(ctx, url)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	name := fmt.Sprintf("m_%d_%d", os.Getpid(), dbSeq.Add(1))
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+name); err != nil {
		t.Fatalf("create database: %v", err)
	}
	cfg, _ := pgxpool.ParseConfig(url)
	cfg.ConnConfig.Database = name
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		pool.Close()
		_, _ = admin.Exec(ctx, "DROP DATABASE "+name+" WITH (FORCE)")
		admin.Close(ctx)
	})
	return pool
}

func mustLoad(t *testing.T, m map[string]string) []Migration {
	t.Helper()
	ms, err := Load(files(m), "migrations")
	if err != nil {
		t.Fatal(err)
	}
	return ms
}

func count(t *testing.T, pool *pgxpool.Pool, q string) int {
	t.Helper()
	var n int
	if err := pool.QueryRow(ctx, q).Scan(&n); err != nil {
		t.Fatalf("%s: %v", q, err)
	}
	return n
}

func TestUpAppliesOnceAndInOrder(t *testing.T) {
	pool := newPool(t)
	ms := mustLoad(t, map[string]string{
		"0001_a.sql": "CREATE TABLE a (id int); INSERT INTO a VALUES (1); INSERT INTO a VALUES (2);", // several statements in one file
		"0002_b.sql": "ALTER TABLE a ADD COLUMN x int DEFAULT 7;",
	})
	applied, err := Up(ctx, pool, ms)
	if err != nil || len(applied) != 2 || applied[0].Version != 1 || applied[1].Version != 2 {
		t.Fatalf("%+v %v", applied, err)
	}
	if n := count(t, pool, `SELECT sum(x) FROM a`); n != 14 {
		t.Errorf("the second file did not run after the first: %d", n)
	}
	// running again changes nothing
	applied, err = Up(ctx, pool, ms)
	if err != nil || len(applied) != 0 {
		t.Errorf("second run: %+v %v", applied, err)
	}
	if n := count(t, pool, `SELECT count(*) FROM schema_migrations`); n != 2 {
		t.Errorf("%d rows recorded", n)
	}
	// a new file added later is the only one applied
	ms = mustLoad(t, map[string]string{
		"0001_a.sql": "CREATE TABLE a (id int); INSERT INTO a VALUES (1); INSERT INTO a VALUES (2);",
		"0002_b.sql": "ALTER TABLE a ADD COLUMN x int DEFAULT 7;",
		"0003_c.sql": "CREATE TABLE c ();",
	})
	applied, err = Up(ctx, pool, ms)
	if err != nil || len(applied) != 1 || applied[0].Name != "c" {
		t.Errorf("third: %+v %v", applied, err)
	}
	st, err := Status(ctx, pool, ms)
	if err != nil || len(st) != 3 || !st[0].Applied || !st[2].Applied || st[2].AppliedAt.IsZero() {
		t.Errorf("status: %+v %v", st, err)
	}
}

func TestAFailingFileLeavesNothingBehind(t *testing.T) {
	pool := newPool(t)
	ms := mustLoad(t, map[string]string{
		"0001_ok.sql":  "CREATE TABLE ok ();",
		"0002_bad.sql": "CREATE TABLE half (); SELECT * FROM does_not_exist;",
		"0003_not.sql": "CREATE TABLE never ();",
	})
	applied, err := Up(ctx, pool, ms)
	if err == nil || !strings.Contains(err.Error(), "0002_bad") || !strings.Contains(err.Error(), "does_not_exist") {
		t.Fatalf("error: %v", err)
	}
	if len(applied) != 1 || applied[0].Name != "ok" {
		t.Errorf("applied before the failure: %+v", applied)
	}
	if n := count(t, pool, `SELECT count(*) FROM pg_tables WHERE tablename IN ('half','never')`); n != 0 {
		t.Errorf("%d table(s) of the failed file or the file after it exist", n)
	}
	if n := count(t, pool, `SELECT count(*) FROM schema_migrations`); n != 1 {
		t.Errorf("%d recorded; only the first file succeeded", n)
	}
	// fixing the file and running again continues from where it stopped
	ms = mustLoad(t, map[string]string{
		"0001_ok.sql":  "CREATE TABLE ok ();",
		"0002_bad.sql": "CREATE TABLE half ();",
		"0003_not.sql": "CREATE TABLE never ();",
	})
	applied, err = Up(ctx, pool, ms)
	if err != nil || len(applied) != 2 {
		t.Errorf("retry: %+v %v", applied, err)
	}
}

func TestEditedOrAheadDatabaseIsRefusedBeforeAnyChange(t *testing.T) {
	pool := newPool(t)
	orig := map[string]string{"0001_a.sql": "CREATE TABLE a ();", "0002_b.sql": "CREATE TABLE b ();"}
	if _, err := Up(ctx, pool, mustLoad(t, orig)); err != nil {
		t.Fatal(err)
	}

	// 1. an applied file was edited
	edited := mustLoad(t, map[string]string{"0001_a.sql": "CREATE TABLE a (id int);", "0002_b.sql": "CREATE TABLE b ();", "0003_c.sql": "CREATE TABLE c ();"})
	applied, err := Up(ctx, pool, edited)
	if err == nil || !strings.Contains(err.Error(), "0001_a was changed after it was applied") || len(applied) != 0 {
		t.Errorf("edited: %+v %v", applied, err)
	}
	if n := count(t, pool, `SELECT count(*) FROM pg_tables WHERE tablename = 'c'`); n != 0 {
		t.Error("a pending file ran although an applied one had been edited")
	}
	if _, err := Status(ctx, pool, edited); err == nil {
		t.Error("status must report the same inconsistency")
	}

	// 2. an applied file was renamed
	renamed := mustLoad(t, map[string]string{"0001_a.sql": "CREATE TABLE a ();", "0002_other.sql": "CREATE TABLE b ();"})
	if _, err := Up(ctx, pool, renamed); err == nil || !strings.Contains(err.Error(), "0002_other was changed") {
		t.Errorf("renamed: %v", err)
	}

	// 3. the database is ahead of this build (an old image against a newer schema)
	old := mustLoad(t, map[string]string{"0001_a.sql": "CREATE TABLE a ();"})
	if _, err := Up(ctx, pool, old); err == nil || !strings.Contains(err.Error(), "[2]") || !strings.Contains(err.Error(), "older than the database") {
		t.Errorf("ahead: %v", err)
	}

	// 4. a hand-made gap
	if _, err := pool.Exec(ctx, `DELETE FROM schema_migrations WHERE version = 1`); err != nil {
		t.Fatal(err)
	}
	if _, err := Up(ctx, pool, mustLoad(t, orig)); err == nil || !strings.Contains(err.Error(), "gap") {
		t.Errorf("gap: %v", err)
	}
}

func TestStatusChangesNothing(t *testing.T) {
	pool := newPool(t)
	ms := mustLoad(t, map[string]string{"0001_a.sql": "CREATE TABLE a ();", "0002_b.sql": "CREATE TABLE b ();"})
	st, err := Status(ctx, pool, ms)
	if err != nil || len(st) != 2 || st[0].Applied || st[1].Applied {
		t.Fatalf("%+v %v", st, err)
	}
	if n := count(t, pool, `SELECT count(*) FROM pg_tables WHERE schemaname = 'public'`); n != 0 {
		t.Errorf("status created %d table(s) on a database that was never migrated", n)
	}
	if _, err := Up(ctx, pool, ms[:1]); err != nil {
		t.Fatal(err)
	}
	st, _ = Status(ctx, pool, ms)
	if !st[0].Applied || st[1].Applied {
		t.Errorf("%+v", st)
	}
}

// Two runners started together (two ECS tasks) must not both apply a file: the
// second waits for the lock and then finds nothing to do.
func TestConcurrentRunnersApplyEachFileOnce(t *testing.T) {
	pool := newPool(t)
	// not idempotent on purpose: applying it twice would fail with "already exists"
	ms := mustLoad(t, map[string]string{
		"0001_a.sql": "CREATE TABLE a (id int); SELECT pg_sleep(0.3);",
		"0002_b.sql": "CREATE TABLE b ();",
	})
	const runners = 6
	// bounded: if the lock were never released the other runners would wait forever
	deadline, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	var wg sync.WaitGroup
	var mu sync.Mutex
	total, failures := 0, []error{}
	for range runners {
		wg.Add(1)
		go func() {
			defer wg.Done()
			applied, err := Up(deadline, pool, ms)
			mu.Lock()
			defer mu.Unlock()
			total += len(applied)
			if err != nil {
				failures = append(failures, err)
			}
		}()
	}
	wg.Wait()
	if len(failures) != 0 || total != 2 {
		t.Errorf("applied %d times in total (want 2), errors: %v", total, failures)
	}
}

func TestLockIsReleasedAfterEveryRun(t *testing.T) {
	pool := newPool(t)
	ms := mustLoad(t, map[string]string{"0001_a.sql": "CREATE TABLE a ();"})
	for range 3 { // pool connections are reused: a leaked session lock would block the next run
		if _, err := Up(ctx, pool, ms); err != nil {
			t.Fatal(err)
		}
	}
	bad := mustLoad(t, map[string]string{"0001_a.sql": "CREATE TABLE a ();", "0002_x.sql": "SELECT nope;"})
	_, _ = Up(ctx, pool, bad)
	if n := count(t, pool, `SELECT count(*) FROM pg_locks WHERE locktype = 'advisory' AND database = (SELECT oid FROM pg_database WHERE datname = current_database())`); n != 0 {
		t.Errorf("%d advisory lock(s) still held", n)
	}
	cctx, cancel := context.WithCancel(ctx)
	cancel()
	_, _ = Up(cctx, pool, ms) // a cancelled run must not leave the lock behind either
	if n := count(t, pool, `SELECT count(*) FROM pg_locks WHERE locktype = 'advisory' AND database = (SELECT oid FROM pg_database WHERE datname = current_database())`); n != 0 {
		t.Errorf("%d advisory lock(s) held after a cancelled run", n)
	}
}

// The real migrations build the real schema, and re-running is a no-op.
func TestShippedMigrationsBuildTheSchema(t *testing.T) {
	pool := newPool(t)
	ms, err := Load(db.Migrations, "migrations")
	if err != nil {
		t.Fatal(err)
	}
	applied, err := Up(ctx, pool, ms)
	if err != nil || len(applied) != len(ms) {
		t.Fatalf("%d of %d: %v", len(applied), len(ms), err)
	}
	for _, table := range []string{"users", "vehicles", "bookings", "booking_events", "app_settings", "schema_migrations"} {
		if n := count(t, pool, `SELECT count(*) FROM pg_tables WHERE schemaname = 'public' AND tablename = '`+table+`'`); n != 1 {
			t.Errorf("table %s missing", table)
		}
	}
	if again, err := Up(ctx, pool, ms); err != nil || len(again) != 0 {
		t.Errorf("rerun: %+v %v", again, err)
	}
}
