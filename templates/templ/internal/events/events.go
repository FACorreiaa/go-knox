// Package events is a small typed event dispatcher. Listeners are registered
// by hand, per event type; a synchronous listener runs inside Dispatch, a
// queued listener becomes a River job (inserted in the caller's transaction
// when DispatchTx is used). In DispatchTx, sync listeners run before commit
// and outside the tx; their side effects survive a rollback.
//
// internal/events must not import services, app/events or routes.
package events

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"sync"

	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"

	"app/internal/broadcast"
)

// key identifies an event type without reflection: each E gets its own
// zero-size key type.
type key[E any] struct{}

var queuedName = regexp.MustCompile(`^[a-z0-9][a-z0-9_]*$`)

type queuedListener struct {
	name string
}

// Dispatcher holds the listeners of every event type.
type Dispatcher struct {
	log *slog.Logger
	b   *broadcast.Broadcaster

	mu         sync.RWMutex
	queue      *river.Client[pgx.Tx]
	sync       map[any][]func(ctx context.Context, e any) error
	queued     map[any][]queuedListener
	names      map[string]struct{}
	addWorkers []func(*river.Workers)
}

// New returns a dispatcher inserting queued listener jobs with queue, which
// may be nil until SetQueue is called. Events implementing ShouldBroadcast are
// published with b.
func New(queue *river.Client[pgx.Tx], b *broadcast.Broadcaster, log *slog.Logger) *Dispatcher {
	return &Dispatcher{
		log:    log,
		b:      b,
		queue:  queue,
		sync:   map[any][]func(context.Context, any) error{},
		queued: map[any][]queuedListener{},
		names:  map[string]struct{}{},
	}
}

// SetQueue sets the River client queued listeners are inserted with.
func (d *Dispatcher) SetQueue(q *river.Client[pgx.Tx]) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.queue = q
}

// Listen registers l to run inside Dispatch for events of type E, in
// registration order.
func Listen[E any](d *Dispatcher, l func(ctx context.Context, e E) error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	k := key[E]{}
	d.sync[k] = append(d.sync[k], func(ctx context.Context, e any) error {
		return l(ctx, e.(E))
	})
}

// ListenQueued registers l to run later, as a River job of kind
// "listener:"+name, for events of type E. E must survive a JSON round trip.
// It panics on an invalid or duplicate name.
func ListenQueued[E any](d *Dispatcher, name string, l func(ctx context.Context, e E) error) {
	if !queuedName.MatchString(name) {
		panic(fmt.Sprintf("events: invalid queued listener name %q", name))
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if _, dup := d.names[name]; dup {
		panic(fmt.Sprintf("events: duplicate queued listener name %q", name))
	}
	d.names[name] = struct{}{}
	k := key[E]{}
	d.queued[k] = append(d.queued[k], queuedListener{name: name})
	d.addWorkers = append(d.addWorkers, func(w *river.Workers) {
		river.AddWorkerArgs(w, ListenerArgs{Name: name}, river.WorkFunc(
			func(ctx context.Context, job *river.Job[ListenerArgs]) error {
				var e E
				if err := json.Unmarshal(job.Args.Event, &e); err != nil {
					return fmt.Errorf("listener %s: decode event: %w", name, err)
				}
				return l(ctx, e)
			}))
	})
}

// ListenerArgs is the River job a queued listener runs as.
type ListenerArgs struct {
	Name  string          `json:"name"`
	Event json.RawMessage `json:"event"`
}

func (a ListenerArgs) Kind() string { return "listener:" + a.Name }

// AddWorkers adds one River worker per queued listener to w.
func (d *Dispatcher) AddWorkers(w *river.Workers) {
	d.mu.RLock()
	defer d.mu.RUnlock()
	for _, add := range d.addWorkers {
		add(w)
	}
}

// Dispatch runs the synchronous listeners of E in order, stopping at the
// first error, then inserts a job for each queued listener.
func Dispatch[E any](ctx context.Context, d *Dispatcher, e E) error {
	return dispatch(ctx, d, e, nil)
}

// DispatchTx is Dispatch with the queued listener jobs inserted in tx, so
// they exist only if tx commits. Sync listeners run before commit and outside
// the tx; their side effects survive a rollback.
func DispatchTx[E any](ctx context.Context, d *Dispatcher, tx pgx.Tx, e E) error {
	return dispatch(ctx, d, e, tx)
}

func dispatch[E any](ctx context.Context, d *Dispatcher, e E, tx pgx.Tx) error {
	k := key[E]{}
	d.mu.RLock()
	syncs := d.sync[k]
	queued := d.queued[k]
	queue := d.queue
	d.mu.RUnlock()

	for _, l := range syncs {
		if err := l(ctx, e); err != nil {
			return err
		}
	}
	if len(queued) > 0 {
		if queue == nil {
			return errors.New("events: queued listeners need a queue (SetQueue)")
		}
		payload, err := json.Marshal(e)
		if err != nil {
			return fmt.Errorf("events: encode %T: %w", e, err)
		}
		for _, q := range queued {
			args := ListenerArgs{Name: q.name, Event: payload}
			if tx != nil {
				_, err = queue.InsertTx(ctx, tx, args, nil)
			} else {
				_, err = queue.Insert(ctx, args, nil)
			}
			if err != nil {
				return fmt.Errorf("events: queue listener %s: %w", q.name, err)
			}
		}
	}
	if sb, ok := any(e).(ShouldBroadcast); ok {
		return publish(ctx, d.b, sb, tx)
	}
	return nil
}

// ShouldBroadcast is implemented by events that are also published to
// broadcast channels, after the listeners ran.
type ShouldBroadcast interface {
	BroadcastOn() []string
	BroadcastAs() (event, data string, err error)
}

func publish(ctx context.Context, b *broadcast.Broadcaster, sb ShouldBroadcast, tx pgx.Tx) error {
	if b == nil {
		return errors.New("events: broadcast events need a broadcaster")
	}
	event, data, err := sb.BroadcastAs()
	if err != nil {
		return fmt.Errorf("events: broadcast %T: %w", sb, err)
	}
	p := b.To(sb.BroadcastOn()...)
	if tx != nil {
		return p.SendTx(ctx, tx, event, data)
	}
	return p.Send(ctx, event, data)
}
