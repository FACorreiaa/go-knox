package jobs_test

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"testing"

	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"
	"github.com/riverqueue/river/rivertest"

	"app/internal/broadcast"
	"app/jobs"
	"app/tests"
)

func TestExampleWorker(t *testing.T) {
	ctx := context.Background()
	pool := tests.DB(t)
	var buf bytes.Buffer
	log := slog.New(slog.NewTextHandler(&buf, nil))

	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tx.Rollback(ctx) })

	w := rivertest.NewWorker(t, riverpgxv5.New(pool), &river.Config{}, &jobs.ExampleWorker{Log: log})
	res, err := w.Work(ctx, t, tx, jobs.ExampleArgs{Message: "hi"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if res.EventKind != river.EventKindJobCompleted {
		t.Fatalf("event = %v, want completed", res.EventKind)
	}
	if !strings.Contains(buf.String(), "hi") {
		t.Fatalf("log does not contain hi: %s", buf.String())
	}
}

func TestInspireWorker(t *testing.T) {
	ctx := context.Background()
	pool := tests.DB(t)
	var buf bytes.Buffer
	log := slog.New(slog.NewTextHandler(&buf, nil))

	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tx.Rollback(ctx) })

	w := rivertest.NewWorker(t, riverpgxv5.New(pool), &river.Config{}, &jobs.InspireWorker{Log: log})
	res, err := w.Work(ctx, t, tx, jobs.InspireArgs{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if res.EventKind != river.EventKindJobCompleted {
		t.Fatalf("event = %v, want completed", res.EventKind)
	}
	if !strings.Contains(buf.String(), "inspire") {
		t.Fatalf("log missing inspire entry: %s", buf.String())
	}
}

// Inserting through a client that has Workers set fails for a kind with no
// registered worker, so a worker missing from jobs.All is caught here.
// Add each new args type to this list.
func TestAllRegistersWorkers(t *testing.T) {
	ctx := context.Background()
	pool := tests.DB(t)
	client, err := river.NewClient(riverpgxv5.New(pool), &river.Config{
		Queues:  map[string]river.QueueConfig{river.QueueDefault: {MaxWorkers: 1}},
		Workers: jobs.All(jobs.Deps{Config: tests.Config(), DB: pool, Log: slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil))}),
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, args := range []river.JobArgs{jobs.ExampleArgs{}, jobs.InspireArgs{}, jobs.SendVerificationEmailArgs{}, broadcast.SendArgs{}, jobs.PruneBroadcastsArgs{}} {
		if _, err := client.Insert(ctx, args, nil); err != nil {
			t.Errorf("%s: %v", args.Kind(), err)
		}
	}
}
