package commands_test

import (
	"context"
	"log/slog"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"

	"app/commands"
	"app/config"
	"app/tests"
)

type slowArgs struct{}

func (slowArgs) Kind() string { return "slow_test" }

type slowWorker struct {
	river.WorkerDefaults[slowArgs]
	started   chan struct{}
	completed atomic.Bool
	ctxErr    atomic.Value // error seen when the job finished
}

func (w *slowWorker) Work(ctx context.Context, _ *river.Job[slowArgs]) error {
	close(w.started)
	time.Sleep(300 * time.Millisecond)
	if err := ctx.Err(); err != nil {
		w.ctxErr.Store(err)
		return err
	}
	w.completed.Store(true)
	return nil
}

// A signal (ctx cancel) drains in-flight jobs instead of cancelling them.
func TestWorkDrainsInFlightJobOnShutdown(t *testing.T) {
	pool := tests.DB(t)
	cfg := config.Config{DatabaseURL: tests.DatabaseURL()}
	w := &slowWorker{started: make(chan struct{})}
	workers := river.NewWorkers()
	river.AddWorker(workers, w)

	inserter, err := river.NewClient(riverpgxv5.New(pool), &river.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := inserter.Insert(context.Background(), slowArgs{}, nil); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	cmd := &commands.Work{
		Config:       cfg,
		Log:          slog.New(slog.NewTextHandler(t.Output(), nil)),
		Workers:      workers,
		PeriodicJobs: []*river.PeriodicJob{},
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Run(ctx, nil) }()

	select {
	case <-w.started:
	case <-time.After(10 * time.Second):
		t.Fatal("job never started")
	}
	cancel() // the "signal"
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Run: %v", err)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("Run did not return")
	}

	if !w.completed.Load() {
		t.Fatalf("in-flight job was cancelled: %v", w.ctxErr.Load())
	}
	var state string
	if err := pool.QueryRow(context.Background(), `SELECT state FROM river_job WHERE kind = 'slow_test'`).Scan(&state); err != nil {
		t.Fatal(err)
	}
	if !strings.EqualFold(state, "completed") {
		t.Fatalf("job state = %q, want completed", state)
	}
}
