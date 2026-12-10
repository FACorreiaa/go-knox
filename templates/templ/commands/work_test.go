package commands_test

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/dbos-inc/dbos-transact-golang/dbos"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"

	"app/bootstrap"
	"app/commands"
	"app/config"
	"app/database/factories"
	"app/events"
	ievents "app/internal/events"
	"app/tests"
	"app/workflows"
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

// workRun is a queue:work run in the background. done is closed when Run
// returns, and err is then its result.
type workRun struct {
	done chan struct{}
	err  error
}

// startWork runs cmd until the returned stop is called, which cancels its
// context and returns Run's error. stop is also a test cleanup, registered
// after tests.DB, so queue:work stops before the tables are truncated.
func startWork(t *testing.T, cmd *commands.Work) (run *workRun, stop func() error) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	run = &workRun{done: make(chan struct{})}
	go func() {
		run.err = cmd.Run(ctx, nil)
		close(run.done)
	}()
	stop = func() error {
		cancel()
		select {
		case <-run.done:
			return run.err
		case <-time.After(20 * time.Second):
			return errors.New("Run did not return within 20s")
		}
	}
	t.Cleanup(func() { _ = stop() })
	return run, stop
}

// pollUntil checks cond every 20ms until it holds, failing the test after 15s
// or as soon as Run returns.
func pollUntil(t *testing.T, run *workRun, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for !cond() {
		select {
		case <-run.done:
			t.Fatalf("Run returned while waiting for %s: %v", what, run.err)
		default:
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out after 15s waiting for %s", what)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// insertStartOnboarding queues the start_onboarding listener for userID, as
// registering does.
func insertStartOnboarding(t *testing.T, pool *pgxpool.Pool, userID int64) {
	t.Helper()
	payload, err := json.Marshal(events.UserRegistered{UserID: userID})
	if err != nil {
		t.Fatal(err)
	}
	inserter, err := river.NewClient(riverpgxv5.New(pool), &river.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := inserter.Insert(context.Background(), ievents.ListenerArgs{Name: "start_onboarding", Event: payload}, nil); err != nil {
		t.Fatal(err)
	}
}

func workCommand(t *testing.T, reminderAfter time.Duration) *commands.Work {
	cfg := tests.Config()
	cfg.DatabaseURL = tests.DatabaseURL()
	cfg.MailMailer = "log"
	cfg.OnboardingReminderAfter = reminderAfter
	return &commands.Work{
		Config: cfg,
		Log:    slog.New(slog.NewTextHandler(t.Output(), &slog.HandlerOptions{Level: slog.LevelWarn})),
		Boot:   bootstrap.Boot,
	}
}

// queue:work as production builds it (bootstrap.Boot, default workers and
// schedule, the log mailer, DBOS) runs the start_onboarding listener, the
// onboarding workflow it starts, and both mail jobs the workflow enqueues.
func TestWorkRunsQueuedListenerWithProductionWiring(t *testing.T) {
	pool := tests.DB(t)
	ctx := context.Background()
	u, err := factories.CreateUser(ctx, pool)
	if err != nil {
		t.Fatal(err)
	}
	insertStartOnboarding(t, pool, u.ID)
	run, stop := startWork(t, workCommand(t, 200*time.Millisecond))

	pollUntil(t, run, "listener:start_onboarding to complete", func() bool {
		var n int
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM river_job
			WHERE kind = 'listener:start_onboarding' AND state = 'completed'`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n == 1
	})
	status, res := tests.WaitWorkflow[workflows.OnboardingResult](t, workflows.OnboardingID(u.ID))
	if status.Status != dbos.WorkflowStatusSuccess || !res.Reminded {
		t.Fatalf("status %s, result %+v; want SUCCESS, reminded", status.Status, res)
	}
	pollUntil(t, run, "the verification and reminder jobs to complete", func() bool {
		var first, reminders int
		if err := pool.QueryRow(ctx, `SELECT
				count(*) FILTER (WHERE NOT coalesce((args->>'reminder')::boolean, false)),
				count(*) FILTER (WHERE coalesce((args->>'reminder')::boolean, false))
			FROM river_job WHERE kind = 'send_verification_email' AND state = 'completed'
			  AND (args->>'user_id')::bigint = $1`, u.ID).Scan(&first, &reminders); err != nil {
			t.Fatal(err)
		}
		return first == 1 && reminders == 1
	})
	if err := stop(); err != nil {
		t.Fatalf("Run: %v", err)
	}
}

// Stopping queue:work shuts DBOS down rather than cancelling its workflows:
// one asleep mid-run stays PENDING, for the next worker to resume.
func TestWorkStopsWorkflows(t *testing.T) {
	pool := tests.DB(t)
	ctx := context.Background()
	u, err := factories.CreateUser(ctx, pool)
	if err != nil {
		t.Fatal(err)
	}
	insertStartOnboarding(t, pool, u.ID)
	cmd := workCommand(t, time.Hour)
	wf, err := workflows.NewClient(ctx, cmd.Config, cmd.Log)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = dbos.Shutdown(wf, 5*time.Second) })
	run, stop := startWork(t, cmd)

	id := workflows.OnboardingID(u.ID)
	pollUntil(t, run, "the onboarding workflow to sleep", func() bool {
		steps, err := dbos.GetWorkflowSteps(wf, id)
		if err != nil {
			t.Fatalf("GetWorkflowSteps: %v", err)
		}
		return slices.ContainsFunc(steps, func(s dbos.StepInfo) bool { return s.StepName == "DBOS.sleep" })
	})

	if err := stop(); err != nil {
		t.Fatalf("Run: %v", err)
	}
	h, err := dbos.RetrieveWorkflow[workflows.OnboardingResult](wf, id)
	if err != nil {
		t.Fatal(err)
	}
	st, err := h.GetStatus()
	if err != nil {
		t.Fatal(err)
	}
	if st.Status != dbos.WorkflowStatusPending {
		t.Fatalf("status after queue:work stopped %s, want PENDING", st.Status)
	}
}
