package database_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"app/database"
	"app/tests"
)

func TestMigrateIdempotent(t *testing.T) {
	pool := tests.DB(t)
	ctx := context.Background()

	for i := range 2 {
		if err := database.Migrate(ctx, pool); err != nil {
			t.Fatalf("migrate run %d: %v", i+1, err)
		}
	}
	for _, table := range []string{"users", "sessions", "river_job"} {
		var reg *string
		if err := pool.QueryRow(ctx, `SELECT to_regclass($1)::text`, "public."+table).Scan(&reg); err != nil {
			t.Fatal(err)
		}
		if reg == nil {
			t.Errorf("table %s does not exist", table)
		}
	}
}

// resetSchema empties the database and re-migrates it when the test ends,
// so later tests still find their tables.
func resetSchema(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	ctx := context.Background()
	t.Cleanup(func() {
		if err := database.Migrate(ctx, pool); err != nil {
			t.Errorf("re-migrate: %v", err)
		}
	})
	if _, err := pool.Exec(ctx, `DROP SCHEMA public CASCADE; CREATE SCHEMA public`); err != nil {
		t.Fatal(err)
	}
}

func TestMigrateConcurrent(t *testing.T) {
	pool := tests.DB(t)
	ctx := context.Background()
	resetSchema(t, pool)

	var wg sync.WaitGroup
	errs := make([]error, 2)
	for i := range errs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs[i] = database.Migrate(ctx, pool)
		}()
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Errorf("migrate %d: %v", i, err)
		}
	}
	for _, table := range []string{"users", "sessions", "river_job"} {
		var reg *string
		if err := pool.QueryRow(ctx, `SELECT to_regclass($1)::text`, "public."+table).Scan(&reg); err != nil {
			t.Fatal(err)
		}
		if reg == nil {
			t.Errorf("table %s missing after concurrent migrate", table)
		}
	}
}

func TestMigrateHoldsAdvisoryLock(t *testing.T) {
	pool := tests.DB(t)
	ctx := context.Background()

	holder, err := pool.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	released := false
	release := func() {
		if released {
			return
		}
		released = true
		if _, err := holder.Exec(ctx, `SELECT pg_advisory_unlock(hashtext('goknox-migrate'))`); err != nil {
			t.Error(err)
		}
		holder.Release()
	}
	defer release()
	if _, err := holder.Exec(ctx, `SELECT pg_advisory_lock(hashtext('goknox-migrate'))`); err != nil {
		t.Fatal(err)
	}

	done := make(chan error, 1)
	go func() { done <- database.Migrate(ctx, pool) }()

	select {
	case err := <-done:
		t.Fatalf("Migrate finished while the lock was held: %v", err)
	case <-time.After(200 * time.Millisecond):
	}

	release()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("Migrate did not finish after the lock was released")
	}
}

func TestMigrateCreatesDBOSSchema(t *testing.T) {
	pool := tests.DB(t)
	var n int
	if err := pool.QueryRow(context.Background(),
		`SELECT count(*) FROM pg_tables WHERE schemaname = 'dbos' AND tablename = 'workflow_status'`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("dbos.workflow_status tables = %d, want 1", n)
	}
}

func TestFreshDropsDBOSState(t *testing.T) {
	pool := tests.DB(t)
	ctx := context.Background()
	if _, err := pool.Exec(ctx, `INSERT INTO dbos.workflow_status (workflow_uuid, status, name) VALUES ('fresh-probe', 'SUCCESS', 'probe')`); err != nil {
		t.Fatal(err)
	}
	if err := database.Fresh(ctx, pool); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM dbos.workflow_status`).Scan(&n); err != nil {
		t.Fatalf("dbos.workflow_status missing after Fresh: %v", err)
	}
	if n != 0 {
		t.Fatalf("%d dbos rows survived Fresh, want 0", n)
	}
}
