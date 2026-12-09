// Package broadcast publishes messages to named channels. A message is a row
// in the broadcasts table plus a NOTIFY carrying its id; readers follow the
// ids in order.
//
// Publishing takes a transaction-scoped advisory lock, so rows commit in id
// order and a reader that has seen id N never misses a lower id appearing
// later.
//
// internal/broadcast must not import services, app/events or routes.
package broadcast

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"
)

// NotifyChannel is the Postgres NOTIFY channel; the payload is a row id as
// decimal text.
const NotifyChannel = "broadcasts"

var nameRe = regexp.MustCompile(`^[A-Za-z0-9_-]+(\.[A-Za-z0-9_-]+)*$`)

// ValidName reports whether channel is a valid channel name: dot-separated
// words of letters, digits, "_" and "-", at most 100 bytes.
func ValidName(channel string) bool {
	return len(channel) <= 100 && nameRe.MatchString(channel)
}

// Message is one row of the broadcasts table.
type Message struct {
	ID      int64
	Channel string
	Event   string
	Data    string
}

// SendArgs is the River job kind "broadcast": the deferred publish SendTx
// inserts in the caller's transaction.
type SendArgs struct {
	Channels []string `json:"channels"`
	Event    string   `json:"event"`
	Data     string   `json:"data"`
}

func (SendArgs) Kind() string { return "broadcast" }

// Broadcaster publishes messages. db may be nil if only SendTx is used.
type Broadcaster struct {
	db *pgxpool.Pool

	mu    sync.RWMutex
	queue *river.Client[pgx.Tx]
}

// New returns a Broadcaster. It does not touch the database. queue may be nil
// until SetQueue is called; only SendTx needs it.
func New(db *pgxpool.Pool, queue *river.Client[pgx.Tx]) *Broadcaster {
	return &Broadcaster{db: db, queue: queue}
}

// SetQueue sets the River client SendTx inserts jobs with.
func (b *Broadcaster) SetQueue(q *river.Client[pgx.Tx]) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.queue = q
}

// Pending is a message addressed to channels, not yet sent.
type Pending struct {
	b        *Broadcaster
	channels []string
}

// To addresses a message to channels.
func (b *Broadcaster) To(channels ...string) Pending {
	return Pending{b: b, channels: channels}
}

func (p Pending) validate(event string) error {
	if len(p.channels) == 0 {
		return errors.New("broadcast: no channels")
	}
	for _, c := range p.channels {
		if !ValidName(c) {
			return fmt.Errorf("broadcast: invalid channel name %q", c)
		}
	}
	if event == "" {
		return errors.New("broadcast: empty event")
	}
	if strings.ContainsAny(event, "\r\n") {
		return errors.New("broadcast: event contains CR or LF")
	}
	return nil
}

// Send publishes now: in one transaction it takes the publish lock, inserts a
// row per channel and notifies with the last id.
func (p Pending) Send(ctx context.Context, event, data string) error {
	if err := p.validate(event); err != nil {
		return err
	}
	if p.b.db == nil {
		return errors.New("broadcast: no database")
	}
	tx, err := p.b.db.Begin(ctx)
	if err != nil {
		return fmt.Errorf("broadcast: begin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('goknox-broadcast'))`); err != nil {
		return fmt.Errorf("broadcast: lock: %w", err)
	}
	var last int64
	for _, c := range p.channels {
		err := tx.QueryRow(ctx,
			`INSERT INTO broadcasts (channel, event, data) VALUES ($1, $2, $3) RETURNING id`,
			c, event, data).Scan(&last)
		if err != nil {
			return fmt.Errorf("broadcast: insert: %w", err)
		}
	}
	if _, err := tx.Exec(ctx, `SELECT pg_notify($1, $2)`, NotifyChannel, strconv.FormatInt(last, 10)); err != nil {
		return fmt.Errorf("broadcast: notify: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("broadcast: commit: %w", err)
	}
	return nil
}

// SendTx publishes after tx commits: it inserts a "broadcast" River job in tx
// and writes nothing to broadcasts itself.
func (p Pending) SendTx(ctx context.Context, tx pgx.Tx, event, data string) error {
	if err := p.validate(event); err != nil {
		return err
	}
	p.b.mu.RLock()
	queue := p.b.queue
	p.b.mu.RUnlock()
	if queue == nil {
		return errors.New("broadcast: SendTx needs a queue (SetQueue)")
	}
	args := SendArgs{Channels: p.channels, Event: event, Data: data}
	if _, err := queue.InsertTx(ctx, tx, args, nil); err != nil {
		return fmt.Errorf("broadcast: queue job: %w", err)
	}
	return nil
}

// LastID returns the highest broadcast id, or 0 when there are none.
func LastID(ctx context.Context, db *pgxpool.Pool) (int64, error) {
	var id int64
	if err := db.QueryRow(ctx, `SELECT coalesce(max(id), 0) FROM broadcasts`).Scan(&id); err != nil {
		return 0, fmt.Errorf("broadcast: last id: %w", err)
	}
	return id, nil
}

// Prune deletes every row up to the newest one older than olderThan and
// returns how many it deleted. It deletes a contiguous id prefix even if
// created_at is out of id order. In the same statement (so the same
// transaction) it raises each affected channel's watermark in
// broadcast_prunes to the highest id deleted there, which is what
// CursorState checks.
func Prune(ctx context.Context, db *pgxpool.Pool, olderThan time.Duration) (int64, error) {
	var n int64
	err := db.QueryRow(ctx, `WITH deleted AS (
			DELETE FROM broadcasts WHERE id <= (
				SELECT max(id) FROM broadcasts WHERE created_at < now() - make_interval(secs => $1))
			RETURNING channel, id
		), marks AS (
			INSERT INTO broadcast_prunes (channel, max_id)
			SELECT channel, max(id) FROM deleted GROUP BY channel
			ON CONFLICT (channel) DO UPDATE
				SET max_id = greatest(broadcast_prunes.max_id, EXCLUDED.max_id)
		)
		SELECT count(*) FROM deleted`, olderThan.Seconds()).Scan(&n)
	if err != nil {
		return 0, fmt.Errorf("broadcast: prune: %w", err)
	}
	return n, nil
}
