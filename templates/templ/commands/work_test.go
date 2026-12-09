package commands_test

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"

	"app/bootstrap"
	"app/commands"
	"app/config"
	"app/database/factories"
	"app/events"
	ievents "app/internal/events"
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
		Boot:         bootstrap.Boot,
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

// Without Boot no queued listener has a worker, so queue:work must refuse
// to start rather than silently drop verification mail.
func TestWorkRequiresBoot(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	cmd := &commands.Work{
		Config: config.Config{DatabaseURL: tests.DatabaseURL()},
		Log:    slog.New(slog.NewTextHandler(t.Output(), nil)),
	}
	err := cmd.Run(ctx, nil)
	if err == nil || !strings.Contains(err.Error(), "Boot") {
		t.Fatalf("Run without Boot = %v, want an error naming Boot", err)
	}
}

// queue:work as production builds it (bootstrap.Boot, default workers and
// schedule, the log mailer) runs a queued listener and the mail job it
// enqueues.
func TestWorkRunsQueuedListenerWithProductionWiring(t *testing.T) {
	pool := tests.DB(t)
	ctx := context.Background()
	u, err := factories.CreateUser(ctx, pool)
	if err != nil {
		t.Fatal(err)
	}
	payload, err := json.Marshal(events.UserRegistered{UserID: u.ID})
	if err != nil {
		t.Fatal(err)
	}
	inserter, err := river.NewClient(riverpgxv5.New(pool), &river.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := inserter.Insert(ctx, ievents.ListenerArgs{Name: "send_verification_email", Event: payload}, nil); err != nil {
		t.Fatal(err)
	}

	cfg := tests.Config()
	cfg.DatabaseURL = tests.DatabaseURL()
	cfg.MailMailer = "log"
	runCtx, cancel := context.WithCancel(ctx)
	cmd := &commands.Work{
		Config: cfg,
		Log:    slog.New(slog.NewTextHandler(t.Output(), &slog.HandlerOptions{Level: slog.LevelWarn})),
		Boot:   bootstrap.Boot,
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Run(runCtx, nil) }()
	stop := func() error {
		cancel()
		select {
		case err := <-done:
			done <- nil // a later stop returns at once
			return err
		case <-time.After(20 * time.Second):
			return errors.New("Run did not return within 20s")
		}
	}
	// Registered after tests.DB, so River stops before the tables are truncated.
	t.Cleanup(func() { _ = stop() })

	deadline := time.Now().Add(15 * time.Second)
	for _, kind := range []string{"listener:send_verification_email", "send_verification_email"} {
		for {
			var state string
			err := pool.QueryRow(ctx, `SELECT coalesce((SELECT state::text FROM river_job WHERE kind = $1 ORDER BY id LIMIT 1), '')`, kind).Scan(&state)
			if err != nil {
				t.Fatal(err)
			}
			if state == "completed" {
				break
			}
			if time.Now().After(deadline) {
				t.Fatalf("job %s state %q after 15s, want completed", kind, state)
			}
			time.Sleep(20 * time.Millisecond)
		}
	}
	if err := stop(); err != nil {
		t.Fatalf("Run: %v", err)
	}
}
