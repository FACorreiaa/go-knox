package database_test

import (
	"context"
	"sync"
	"testing"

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

func TestMigrateConcurrent(t *testing.T) {
	pool := tests.DB(t)
	ctx := context.Background()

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
}
