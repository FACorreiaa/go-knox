package tests_test

import (
	"context"
	"testing"

	"app/tests"
)

// A table the app adds later is truncated too (with its identity reset),
// while the migration bookkeeping tables keep their rows.
func TestDBTruncatesEveryTable(t *testing.T) {
	ctx := context.Background()
	pool := tests.DB(t)
	if _, err := pool.Exec(ctx, `CREATE TABLE truncate_probe (id bigserial PRIMARY KEY)`); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = pool.Exec(ctx, `DROP TABLE IF EXISTS truncate_probe`) })

	t.Run("writes", func(t *testing.T) {
		if _, err := tests.DB(t).Exec(ctx, `INSERT INTO truncate_probe DEFAULT VALUES`); err != nil {
			t.Fatal(err)
		}
	})

	var n int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM truncate_probe`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatalf("truncate_probe has %d rows after the test, want 0", n)
	}
	var id int64
	if err := pool.QueryRow(ctx, `INSERT INTO truncate_probe DEFAULT VALUES RETURNING id`).Scan(&id); err != nil {
		t.Fatal(err)
	}
	if id != 1 {
		t.Errorf("identity not restarted: id = %d", id)
	}
	for _, tbl := range []string{"goose_db_version", "river_migration"} {
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM `+tbl).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n == 0 {
			t.Errorf("%s was truncated", tbl)
		}
	}
}
