package events_test

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"
	"github.com/riverqueue/river/rivertest"

	"app/internal/broadcast"
	"app/internal/events"
	"app/tests"
)

type ping struct {
	N int `json:"n"`
}

var errBoom = errors.New("boom")

func newDispatcher(t *testing.T) *events.Dispatcher {
	t.Helper()
	q, err := river.NewClient(riverpgxv5.New(tests.DB(t)), &river.Config{})
	if err != nil {
		t.Fatal(err)
	}
	return events.New(q, broadcast.New(tests.DB(t), q), nil)
}

func TestSyncListenersRunInOrderAndStopAtFirstError(t *testing.T) {
	d := newDispatcher(t)
	var got []string
	events.Listen(d, func(context.Context, ping) error { got = append(got, "a"); return nil })
	events.Listen(d, func(context.Context, ping) error { got = append(got, "b"); return errBoom })
	events.Listen(d, func(context.Context, ping) error { got = append(got, "c"); return nil })
	err := events.Dispatch(context.Background(), d, ping{N: 1})
	if !errors.Is(err, errBoom) {
		t.Fatalf("err = %v, want errBoom", err)
	}
	if len(got) != 2 || got[0] != "a" || got[1] != "b" {
		t.Fatalf("recorded %v, want [a b]", got)
	}
}

func TestQueuedListenerInsertsJob(t *testing.T) {
	d := newDispatcher(t)
	events.ListenQueued(d, "notify_me", func(context.Context, ping) error { return nil })
	if err := events.Dispatch(context.Background(), d, ping{N: 7}); err != nil {
		t.Fatal(err)
	}
	job := rivertest.RequireInserted(context.Background(), t, riverpgxv5.New(tests.DB(t)),
		&events.ListenerArgs{Name: "notify_me"}, nil)
	// args are stored as jsonb, which may reformat whitespace
	var got ping
	if err := json.Unmarshal(job.Args.Event, &got); err != nil || got.N != 7 {
		t.Fatalf("event = %s (%v), want {\"n\":7}", job.Args.Event, err)
	}
}

func TestDispatchTxRollbackDropsQueuedListeners(t *testing.T) {
	ctx := context.Background()
	pool := tests.DB(t)
	d := newDispatcher(t)
	events.ListenQueued(d, "notify_me", func(context.Context, ping) error { return nil })
	count := func() int {
		var n int
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM river_job WHERE kind='listener:notify_me'`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	dispatch := func(finish func(pgx.Tx) error) {
		tx, err := pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = tx.Rollback(ctx) }()
		if err := events.DispatchTx(ctx, d, tx, ping{N: 1}); err != nil {
			t.Fatal(err)
		}
		if err := finish(tx); err != nil {
			t.Fatal(err)
		}
	}
	dispatch(func(tx pgx.Tx) error { return tx.Rollback(ctx) })
	if n := count(); n != 0 {
		t.Fatalf("after rollback: %d jobs, want 0", n)
	}
	dispatch(func(tx pgx.Tx) error { return tx.Commit(ctx) })
	if n := count(); n != 1 {
		t.Fatalf("after commit: %d jobs, want 1", n)
	}
}

func TestDuplicateQueuedNamePanics(t *testing.T) {
	d := newDispatcher(t)
	events.ListenQueued(d, "same", func(context.Context, ping) error { return nil })
	defer func() {
		if recover() == nil {
			t.Fatal("no panic on duplicate name")
		}
	}()
	events.ListenQueued(d, "same", func(context.Context, ping) error { return nil })
}

func TestInvalidQueuedNamePanics(t *testing.T) {
	d := newDispatcher(t)
	defer func() {
		if recover() == nil {
			t.Fatal("no panic on invalid name")
		}
	}()
	events.ListenQueued(d, "Bad-Name", func(context.Context, ping) error { return nil })
}

func TestAddWorkersRunsQueuedListener(t *testing.T) {
	ctx := context.Background()
	d := newDispatcher(t)
	var mu sync.Mutex
	var got []ping
	events.ListenQueued(d, "notify_me", func(_ context.Context, e ping) error {
		mu.Lock()
		defer mu.Unlock()
		got = append(got, e)
		return nil
	})
	workers := river.NewWorkers()
	d.AddWorkers(workers)
	if err := events.Dispatch(ctx, d, ping{N: 7}); err != nil {
		t.Fatal(err)
	}

	client, err := river.NewClient(riverpgxv5.New(tests.DB(t)), &river.Config{
		Queues:            map[string]river.QueueConfig{river.QueueDefault: {MaxWorkers: 2}},
		Workers:           workers,
		FetchCooldown:     10 * time.Millisecond,
		FetchPollInterval: 10 * time.Millisecond,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := client.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer func() {
		stopCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := client.Stop(stopCtx); err != nil {
			t.Errorf("stop: %v", err)
		}
	}()
	deadline := time.Now().Add(10 * time.Second)
	for {
		mu.Lock()
		n := len(got)
		mu.Unlock()
		if n > 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("listener did not run within 10s")
		}
		time.Sleep(20 * time.Millisecond)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(got) != 1 || got[0].N != 7 {
		t.Fatalf("listener got %v, want [{7}]", got)
	}
}

type shout struct{}

func (shout) BroadcastOn() []string                { return []string{"c"} }
func (shout) BroadcastAs() (string, string, error) { return "evt", "<p>x</p>", nil }

func TestDispatchBroadcastsShouldBroadcastEvent(t *testing.T) {
	ctx := context.Background()
	pool := tests.DB(t)
	d := newDispatcher(t)

	if err := events.Dispatch(ctx, d, shout{}); err != nil {
		t.Fatal(err)
	}
	var channel, event, data string
	err := pool.QueryRow(ctx, `SELECT channel, event, data FROM broadcasts`).Scan(&channel, &event, &data)
	if err != nil {
		t.Fatal(err)
	}
	if channel != "c" || event != "evt" || data != "<p>x</p>" {
		t.Fatalf("row = %q %q %q", channel, event, data)
	}

	if _, err := pool.Exec(ctx, `TRUNCATE broadcasts`); err != nil {
		t.Fatal(err)
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := events.DispatchTx(ctx, d, tx, shout{}); err != nil {
		t.Fatal(err)
	}
	if err := tx.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	var rows, jobs int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM broadcasts`).Scan(&rows); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM river_job WHERE kind = 'broadcast'`).Scan(&jobs); err != nil {
		t.Fatal(err)
	}
	if rows != 0 || jobs != 0 {
		t.Fatalf("after rollback: %d rows, %d jobs; want none", rows, jobs)
	}
}
