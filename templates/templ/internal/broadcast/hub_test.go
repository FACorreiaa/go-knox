package broadcast_test

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"app/internal/broadcast"
	"app/tests"
)

// startHub runs a hub until the test ends and waits for it to be ready,
// after applying opts to it. The
// returned stop cancels it, waits for Run and returns Run's error; it is safe
// to call more than once.
func startHub(t *testing.T, db *pgxpool.Pool, opts ...func(*broadcast.Hub)) (*broadcast.Hub, func() error) {
	t.Helper()
	h := broadcast.NewHub(db, slog.New(slog.NewTextHandler(io.Discard, nil)))
	for _, o := range opts {
		o(h) // before Run, so Run's goroutine sees it
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- h.Run(ctx) }()
	var runErr error
	stopped := false
	stop := func() error {
		if !stopped {
			cancel()
			runErr = <-done
			stopped = true
		}
		return runErr
	}
	t.Cleanup(func() { _ = stop() })
	select {
	case <-h.Ready():
	case err := <-done:
		t.Fatalf("hub Run returned before ready: %v", err)
	case <-time.After(5 * time.Second):
		t.Fatal("hub not ready within 5s")
	}
	return h, stop
}

func recv(t *testing.T, sub *broadcast.Subscription, timeout time.Duration) broadcast.Message {
	t.Helper()
	select {
	case m, ok := <-sub.C():
		if !ok {
			t.Fatalf("subscription closed: %v", sub.Err())
		}
		return m
	case <-time.After(timeout):
		t.Fatalf("no message within %s", timeout)
	}
	return broadcast.Message{}
}

// closedWithin reports whether sub.C() is closed within timeout, failing the
// test if a message arrives instead.
func closedWithin(t *testing.T, sub *broadcast.Subscription, timeout time.Duration) bool {
	t.Helper()
	deadline := time.After(timeout)
	for {
		select {
		case m, ok := <-sub.C():
			if !ok {
				return true
			}
			_ = m // buffered messages before the close are fine
		case <-deadline:
			return false
		}
	}
}

func TestHubDeliversToSubscriber(t *testing.T) {
	ctx := context.Background()
	db := tests.DB(t)
	h, _ := startHub(t, db)
	sub := h.Subscribe([]string{"c"})
	defer sub.Close()

	b := broadcast.New(db, nil)
	if err := b.To("c").Send(ctx, "note", "hello"); err != nil {
		t.Fatal(err)
	}
	m := recv(t, sub, 2*time.Second)
	last, err := broadcast.LastID(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	if m.ID != last || m.Channel != "c" || m.Event != "note" || m.Data != "hello" {
		t.Fatalf("message = %+v, want id %d on c note/hello", m, last)
	}

	if err := b.To("other").Send(ctx, "note", "nope"); err != nil {
		t.Fatal(err)
	}
	select {
	case m := <-sub.C():
		t.Fatalf("got %+v for another channel", m)
	case <-time.After(200 * time.Millisecond):
	}
}

func TestTwoHubsBothReceive(t *testing.T) {
	ctx := context.Background()
	db := tests.DB(t)
	h1, _ := startHub(t, db)
	h2, _ := startHub(t, db)
	s1 := h1.Subscribe([]string{"c"})
	defer s1.Close()
	s2 := h2.Subscribe([]string{"c"})
	defer s2.Close()

	if err := broadcast.New(db, nil).To("c").Send(ctx, "note", "both"); err != nil {
		t.Fatal(err)
	}
	m1 := recv(t, s1, 2*time.Second)
	m2 := recv(t, s2, 2*time.Second)
	if m1 != m2 || m1.Data != "both" {
		t.Fatalf("hub1 got %+v, hub2 got %+v", m1, m2)
	}
}

func TestHubReconnectReplaysMissed(t *testing.T) {
	ctx := context.Background()
	db := tests.DB(t)
	h, _ := startHub(t, db)
	sub := h.Subscribe([]string{"c"})
	defer sub.Close()

	// pg_stat_activity is server-wide: the dev database's serve hub shares
	// this server, and earlier tests' hub backends may still be closing.
	// Wait until this hub's backend is the only one in this database.
	const hubBackends = `FROM pg_stat_activity
		WHERE application_name = 'goknox-broadcast-hub' AND datname = current_database()`
	var listed int
	for deadline := time.Now().Add(2 * time.Second); ; {
		if err := db.QueryRow(ctx, `SELECT count(*) `+hubBackends).Scan(&listed); err != nil {
			t.Fatal(err)
		}
		if listed == 1 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("%d hub backends in this database after 2s, want 1", listed)
		}
		time.Sleep(20 * time.Millisecond)
	}
	var killed int
	if err := db.QueryRow(ctx, `SELECT count(pg_terminate_backend(pid)) `+hubBackends).Scan(&killed); err != nil {
		t.Fatal(err)
	}
	if killed != 1 {
		t.Fatalf("terminated %d hub backends, want 1", killed)
	}

	b := broadcast.New(db, nil)
	for i := range 3 {
		if err := b.To("c").Send(ctx, "note", fmt.Sprint(i)); err != nil {
			t.Fatal(err)
		}
	}
	var prev int64
	for i := range 3 {
		m := recv(t, sub, 5*time.Second)
		if m.ID <= prev || m.Data != fmt.Sprint(i) {
			t.Fatalf("message %d = %+v after id %d", i, m, prev)
		}
		prev = m.ID
	}
	select {
	case m := <-sub.C():
		t.Fatalf("extra message %+v", m)
	case <-time.After(200 * time.Millisecond):
	}
}

func TestHubDropsSlowSubscriber(t *testing.T) {
	ctx := context.Background()
	db := tests.DB(t)
	h, _ := startHub(t, db)
	slow := h.Subscribe([]string{"c"})
	defer slow.Close()
	fast := h.Subscribe([]string{"c"})
	defer fast.Close()

	// Send and receive in lockstep so fast never has more than one message
	// queued, while slow's buffer fills and overflows at message 65.
	b := broadcast.New(db, nil)
	for i := range 100 {
		if err := b.To("c").Send(ctx, "note", fmt.Sprint(i)); err != nil {
			t.Fatal(err)
		}
		if m := recv(t, fast, 2*time.Second); m.Data != fmt.Sprint(i) {
			t.Fatalf("fast got %q, want %d", m.Data, i)
		}
	}
	n := 0
	for range slow.C() {
		n++
	}
	if n != 64 {
		t.Fatalf("slow buffered %d messages before closing, want 64", n)
	}
	if slow.Err() != broadcast.ErrSlow {
		t.Fatalf("slow.Err() = %v, want ErrSlow", slow.Err())
	}
	if fast.Err() != nil {
		t.Fatalf("fast.Err() = %v, want nil", fast.Err())
	}
}

func TestHubStopClosesSubscriptions(t *testing.T) {
	db := tests.DB(t)
	h, stop := startHub(t, db)
	sub := h.Subscribe([]string{"c"})

	errc := make(chan error, 1)
	go func() { errc <- stop() }()
	if !closedWithin(t, sub, time.Second) {
		t.Fatal("subscription not closed within 1s of stopping the hub")
	}
	if sub.Err() != broadcast.ErrHubStopped {
		t.Fatalf("Err() = %v, want ErrHubStopped", sub.Err())
	}
	select {
	case err := <-errc:
		if err != nil {
			t.Fatalf("Run returned %v, want nil", err)
		}
	case <-time.After(time.Second):
		t.Fatal("Run did not return within 1s")
	}

	// A subscription made after the hub stopped has already ended.
	late := h.Subscribe([]string{"c"})
	if !closedWithin(t, late, time.Second) || late.Err() != broadcast.ErrHubStopped {
		t.Fatalf("late subscription: Err() = %v, want closed with ErrHubStopped", late.Err())
	}
}

func TestHubSubscriptionCloseIsIdempotent(t *testing.T) {
	db := tests.DB(t)
	h, _ := startHub(t, db)
	sub := h.Subscribe([]string{"c"})
	sub.Close()
	sub.Close()
	if _, ok := <-sub.C(); ok {
		t.Fatal("C() still open after Close")
	}
	if sub.Err() != nil {
		t.Fatalf("Err() = %v after Close, want nil", sub.Err())
	}
}

// hubBackendPID waits until exactly one hub backend is connected to this
// database and returns its pid. pg_stat_activity is server-wide, and
// earlier tests' hub backends may still be closing.
func hubBackendPID(t *testing.T, db *pgxpool.Pool) int32 {
	t.Helper()
	ctx := context.Background()
	for deadline := time.Now().Add(2 * time.Second); ; {
		rows, err := db.Query(ctx, `SELECT pid FROM pg_stat_activity
			WHERE application_name = 'goknox-broadcast-hub' AND datname = current_database()`)
		if err != nil {
			t.Fatal(err)
		}
		pids, err := pgx.CollectRows(rows, pgx.RowTo[int32])
		if err != nil {
			t.Fatal(err)
		}
		if len(pids) == 1 {
			return pids[0]
		}
		if time.Now().After(deadline) {
			t.Fatalf("%d hub backends in this database after 2s, want 1", len(pids))
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// A row committed without a NOTIFY still arrives: each quiet wait ends in a
// poll. The poll is not a connection failure, so the hub keeps its
// connection.
func TestHubSafetyPollDeliversWithoutNotify(t *testing.T) {
	ctx := context.Background()
	db := tests.DB(t)
	h, _ := startHub(t, db, func(h *broadcast.Hub) { broadcast.SetPollInterval(h, 50*time.Millisecond) })
	sub := h.Subscribe([]string{"c"})
	defer sub.Close()
	pid := hubBackendPID(t, db)

	for i := range 3 {
		var id int64
		if err := db.QueryRow(ctx, `INSERT INTO broadcasts (channel, event, data)
			VALUES ('c', 'note', $1) RETURNING id`, fmt.Sprint(i)).Scan(&id); err != nil {
			t.Fatal(err)
		}
		if m := recv(t, sub, 2*time.Second); m.ID != id || m.Data != fmt.Sprint(i) {
			t.Fatalf("message %d = %+v, want id %d", i, m, id)
		}
	}
	if got := hubBackendPID(t, db); got != pid {
		t.Fatalf("hub backend pid %d became %d: a quiet wait reconnected", pid, got)
	}
}

// countingHandler counts the hub's "listen failed" warnings.
type countingHandler struct {
	slog.Handler
	mu sync.Mutex
	n  int
}

func (h *countingHandler) Enabled(context.Context, slog.Level) bool { return true }

func (h *countingHandler) Handle(ctx context.Context, r slog.Record) error {
	if r.Level == slog.LevelWarn {
		h.mu.Lock()
		h.n++
		h.mu.Unlock()
	}
	return nil
}

func (h *countingHandler) count() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.n
}

// A failure after LISTEN (here the first query, with no broadcasts table on
// the search path) must back off like a failed connect, not retry every
// 100ms for as long as it lasts.
func TestHubBacksOffWhenCatchUpKeepsFailing(t *testing.T) {
	cfg, err := pgxpool.ParseConfig(tests.DatabaseURL())
	if err != nil {
		t.Fatal(err)
	}
	cfg.ConnConfig.RuntimeParams["search_path"] = "goknox_no_such_schema"
	cfg.MaxConns = 1
	pool, err := pgxpool.NewWithConfig(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	log := &countingHandler{Handler: slog.DiscardHandler}
	h := broadcast.NewHub(pool, slog.New(log))
	ctx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
	defer cancel()
	if err := h.Run(ctx); err != nil {
		t.Fatal(err)
	}
	// Backing off 100, 200, 400 and 800ms fits about 4 attempts in 1.5s;
	// without backoff it is about 15.
	if n := log.count(); n > 6 {
		t.Fatalf("%d attempts in 1.5s; the hub is not backing off", n)
	}
}
