package broadcast

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// HubApplicationName is the application_name of the hub's LISTEN connection.
const HubApplicationName = "goknox-broadcast-hub"

const (
	subscriberBuffer = 64
	loadPage         = 1000
	minBackoff       = 100 * time.Millisecond
	maxBackoff       = 5 * time.Second
	// safetyPoll bounds each wait for a notification. When it passes
	// quietly the hub polls: that delivers anything a lost notification
	// would have announced and, with queryTimeout, notices a half-open
	// connection well before TCP keepalive does.
	safetyPoll = 30 * time.Second
	// queryTimeout bounds each query of a load.
	queryTimeout = 10 * time.Second
)

var (
	// ErrSlow ends a subscription whose buffer was full when a message
	// arrived. The hub never blocks fan-out on one reader.
	ErrSlow = errors.New("broadcast: subscriber too slow")
	// ErrHubStopped ends every subscription when the hub's Run returns.
	ErrHubStopped = errors.New("broadcast: hub stopped")
)

// Hub holds one LISTEN connection and fans messages out to local
// subscribers. Run it once per process.
type Hub struct {
	cfg   *pgx.ConnConfig
	log   *slog.Logger
	ready chan struct{}

	// pollInterval is how long a wait for a notification lasts before the
	// hub polls anyway (safetyPoll; tests shorten it).
	pollInterval time.Duration

	// lastSeen is the highest id loaded; only Run's goroutine touches it.
	lastSeen    int64
	initialised bool

	mu      sync.Mutex
	subs    map[*Subscription]struct{}
	stopped bool
}

// NewHub prepares a hub that connects with db's connection settings on its
// own connection, outside the pool. It does not connect until Run.
func NewHub(db *pgxpool.Pool, log *slog.Logger) *Hub {
	cfg := db.Config().ConnConfig.Copy()
	if cfg.RuntimeParams == nil {
		cfg.RuntimeParams = map[string]string{}
	}
	cfg.RuntimeParams["application_name"] = HubApplicationName
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	return &Hub{cfg: cfg, log: log, ready: make(chan struct{}), pollInterval: safetyPoll, subs: map[*Subscription]struct{}{}}
}

// Ready is closed once the hub first listens and knows the latest id.
func (h *Hub) Ready() <-chan struct{} { return h.ready }

// Run listens until ctx is cancelled, reconnecting with backoff when the
// connection fails. It then ends every subscription with ErrHubStopped and
// returns nil.
func (h *Hub) Run(ctx context.Context) error {
	defer h.stop()
	backoff := minBackoff
	for {
		connected, err := h.listen(ctx)
		if ctx.Err() != nil {
			return nil
		}
		if connected {
			backoff = minBackoff
		}
		h.log.Warn("broadcast hub: listen failed; reconnecting", "err", err, "in", backoff)
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(backoff):
		}
		backoff = min(backoff*2, maxBackoff)
	}
}

// listen connects, LISTENs and delivers until the connection fails or ctx
// is cancelled. connected reports whether it caught up and began delivering:
// a failure before that (connect, LISTEN or the catch-up query) keeps Run's
// backoff growing, so a query that keeps failing is not retried 10 times a
// second.
func (h *Hub) listen(ctx context.Context) (connected bool, err error) {
	conn, err := pgx.ConnectConfig(ctx, h.cfg)
	if err != nil {
		return false, fmt.Errorf("connect: %w", err)
	}
	defer func() {
		closeCtx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		_ = conn.Close(closeCtx)
	}()
	if _, err := conn.Exec(ctx, "LISTEN "+NotifyChannel); err != nil {
		return false, fmt.Errorf("listen: %w", err)
	}
	if !h.initialised {
		// Start from the latest row: subscribers replay older ones themselves.
		if err := conn.QueryRow(ctx, `SELECT coalesce(max(id), 0) FROM broadcasts`).Scan(&h.lastSeen); err != nil {
			return false, fmt.Errorf("last id: %w", err)
		}
		h.initialised = true
		close(h.ready)
	} else if err := h.load(ctx, conn); err != nil {
		// Rows committed while the connection was down.
		return false, err
	}
	for {
		// The payload is not needed: load reads every row after lastSeen,
		// so coalesced or missed notifications lose nothing.
		if err := h.wait(ctx, conn); err != nil {
			return true, err
		}
		if err := h.load(ctx, conn); err != nil {
			return true, err
		}
	}
}

// wait returns when a notification arrives or pollInterval passes without
// one; either way the caller loads next. The quiet case is the safety poll,
// not a failure: the connection stays. Any other error, or ctx ending, is
// returned.
func (h *Hub) wait(ctx context.Context, conn *pgx.Conn) error {
	waitCtx, cancel := context.WithTimeout(ctx, h.pollInterval)
	defer cancel()
	_, err := conn.WaitForNotification(waitCtx)
	switch {
	case err == nil:
		return nil
	case ctx.Err() != nil:
		return ctx.Err()
	case errors.Is(waitCtx.Err(), context.DeadlineExceeded) && pgconn.Timeout(err) && !conn.IsClosed():
		return nil
	default:
		return fmt.Errorf("wait: %w", err)
	}
}

// load delivers every row after lastSeen in id order, a page at a time.
// Publishers commit ids in order, so nothing below a seen id appears later.
func (h *Hub) load(ctx context.Context, conn *pgx.Conn) error {
	for {
		page, err := h.loadPage(ctx, conn)
		if err != nil {
			return fmt.Errorf("load: %w", err)
		}
		for _, m := range page {
			h.deliver(m)
			h.lastSeen = m.ID
		}
		if len(page) < loadPage {
			return nil
		}
	}
}

// loadPage reads up to loadPage rows after lastSeen within queryTimeout,
// so a half-open connection fails here instead of hanging.
func (h *Hub) loadPage(ctx context.Context, conn *pgx.Conn) ([]Message, error) {
	ctx, cancel := context.WithTimeout(ctx, queryTimeout)
	defer cancel()
	rows, err := conn.Query(ctx, `SELECT id, channel, event, data FROM broadcasts
		WHERE id > $1 ORDER BY id LIMIT $2`, h.lastSeen, loadPage)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Message])
}

// deliver sends m to every subscriber of its channel without blocking,
// dropping any subscriber whose buffer is full.
func (h *Hub) deliver(m Message) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for s := range h.subs {
		if _, ok := s.channels[m.Channel]; !ok {
			continue
		}
		select {
		case s.c <- m:
		default:
			h.endLocked(s, ErrSlow)
		}
	}
}

// stop ends every subscription; later Subscribe calls get ended ones.
func (h *Hub) stop() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.stopped = true
	for s := range h.subs {
		h.endLocked(s, ErrHubStopped)
	}
}

// endLocked removes s and closes its channel. h.mu must be held; every send
// to and close of s.c happens under it.
func (h *Hub) endLocked(s *Subscription, err error) {
	if s.ended {
		return
	}
	s.ended, s.err = true, err
	delete(h.subs, s)
	close(s.c)
}

// Subscription receives the messages published to its channels after it
// was made.
type Subscription struct {
	hub      *Hub
	channels map[string]struct{}
	c        chan Message

	// Guarded by hub.mu.
	ended bool
	err   error
}

// Subscribe returns a subscription to channels. On a stopped hub it has
// already ended with ErrHubStopped.
func (h *Hub) Subscribe(channels []string) *Subscription {
	s := &Subscription{hub: h, channels: make(map[string]struct{}, len(channels)), c: make(chan Message, subscriberBuffer)}
	for _, c := range channels {
		s.channels[c] = struct{}{}
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.stopped {
		s.ended, s.err = true, ErrHubStopped
		close(s.c)
		return s
	}
	h.subs[s] = struct{}{}
	return s
}

// C delivers messages in id order. It is closed when the subscription ends,
// for any reason; Err then says why.
func (s *Subscription) C() <-chan Message { return s.c }

// Close ends the subscription. It is safe to call more than once and after
// the hub ended it.
func (s *Subscription) Close() {
	s.hub.mu.Lock()
	defer s.hub.mu.Unlock()
	s.hub.endLocked(s, nil)
}

// Err is ErrSlow or ErrHubStopped if the hub ended the subscription, and nil
// while it is open or after Close.
func (s *Subscription) Err() error {
	s.hub.mu.Lock()
	defer s.hub.mu.Unlock()
	return s.err
}
