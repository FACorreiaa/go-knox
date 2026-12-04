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

func TestAllRegistersWorkers(t *testing.T) {
	// A worker missing from All makes river.NewClient fail on insert-only checks
	// only when queues are set, so build a full client.
	pool := tests.DB(t)
	_, err := river.NewClient(riverpgxv5.New(pool), &river.Config{
		Queues:  map[string]river.QueueConfig{river.QueueDefault: {MaxWorkers: 1}},
		Workers: jobs.All(slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil))),
	})
	if err != nil {
		t.Fatal(err)
	}
}
