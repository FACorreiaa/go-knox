package jobs_test

import (
	"context"
	"testing"

	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"
	"github.com/riverqueue/river/rivertest"

	"app/jobs"
	"app/services"
	"app/tests"
)

func TestSendTxRolledBackPublishesNothing(t *testing.T) {
	ctx := context.Background()
	pool := tests.DB(t)
	var s *services.Services
	c := tests.New(t, tests.WithServices(func(sv *services.Services) { s = sv }))

	count := func(q string) int {
		var n int
		if err := pool.QueryRow(ctx, q).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}

	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Broadcast.To("c").SendTx(ctx, tx, "e", "d"); err != nil {
		t.Fatal(err)
	}
	if err := tx.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	c.DrainJobs()
	if n := count(`SELECT count(*) FROM river_job WHERE kind = 'broadcast'`); n != 0 {
		t.Fatalf("broadcast jobs after rollback = %d", n)
	}
	if n := count(`SELECT count(*) FROM broadcasts`); n != 0 {
		t.Fatalf("broadcast rows after rollback = %d", n)
	}

	tx, err = pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Broadcast.To("c").SendTx(ctx, tx, "e", "d"); err != nil {
		t.Fatal(err)
	}
	if n := count(`SELECT count(*) FROM broadcasts`); n != 0 {
		t.Fatalf("SendTx wrote %d rows before commit", n)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	c.DrainJobs()
	if n := count(`SELECT count(*) FROM broadcasts`); n != 1 {
		t.Fatalf("broadcast rows after commit = %d, want 1", n)
	}
}

func TestPruneBroadcastsWorkerDeletesOldRows(t *testing.T) {
	ctx := context.Background()
	pool := tests.DB(t)
	for _, age := range []string{"2 hours", "0 seconds"} {
		if _, err := pool.Exec(ctx, `INSERT INTO broadcasts (channel, event, data, created_at)
			VALUES ('c', 'e', 'd', now() - $1::interval)`, age); err != nil {
			t.Fatal(err)
		}
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tx.Rollback(ctx) })

	deps := jobs.Deps{Config: tests.Config(), DB: pool}
	w := rivertest.NewWorker(t, riverpgxv5.New(pool), &river.Config{}, &jobs.PruneBroadcastsWorker{Deps: deps})
	if _, err := w.Work(ctx, t, tx, jobs.PruneBroadcastsArgs{}, nil); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM broadcasts`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("rows left = %d, err %v; want 1", n, err)
	}
}
