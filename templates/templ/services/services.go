// Package services holds the long-lived dependencies handlers use. Every
// field is built here, by hand, and passed down explicitly.
package services

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/alexedwards/scs/pgxstore"
	"github.com/alexedwards/scs/v2"
	"github.com/alexedwards/scs/v2/memstore"
	"github.com/dbos-inc/dbos-transact-golang/dbos"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"

	"app/config"
	"app/internal/broadcast"
	"app/internal/events"
	"app/internal/vite"
	"app/public"
)

// HotFile is written by laravel-vite-plugin while `npm run dev` runs.
const HotFile = "public/hot"

type Services struct {
	Config    config.Config
	DB        *pgxpool.Pool
	Queue     *river.Client[pgx.Tx] // insert-only; workers run in queue:work
	Sessions  *scs.SessionManager
	Vite      *vite.Vite
	Log       *slog.Logger
	Events    *events.Dispatcher
	Broadcast *broadcast.Broadcaster
	Channels  *broadcast.Channels
	Hub       *broadcast.Hub   // nil until StartHub
	Workflows dbos.Client      // enqueues and inspects workflows; nil when none was set (route:list)
	UI        UI               // what the user interface adds; see ui.go
	Now       func() time.Time // the throttles' clock; tests replace it before building the server

	closers []func()
	stopHub func()
}

// Option adjusts how New builds the services.
type Option func(*options)

type options struct {
	sessionCleanup time.Duration
	setCleanup     bool
}

// WithSessionCleanup sets how often expired sessions are deleted. 0 disables
// the background goroutine (tests use this to avoid leaking it).
func WithSessionCleanup(interval time.Duration) Option {
	return func(o *options) { o.sessionCleanup, o.setCleanup = interval, true }
}

// New builds the services. db and queue may be nil (route:list builds the
// server without a database); sessions then live in memory.
func New(cfg config.Config, db *pgxpool.Pool, queue *river.Client[pgx.Tx], log *slog.Logger, opts ...Option) *Services {
	var o options
	for _, opt := range opts {
		opt(&o)
	}
	if log == nil {
		log = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	b := broadcast.New(db, queue)
	s := &Services{Config: cfg, DB: db, Queue: queue, Log: log, Broadcast: b, Channels: broadcast.NewChannels(), Events: events.New(queue, b, log), Now: time.Now}

	// scs.New also makes a default in-memory store whose cleanup goroutine
	// runs once a minute and is never stopped: one idle goroutine per New.
	// The store is replaced below. Its StopCleanup cannot be called safely,
	// because the goroutine creates the stop channel itself, after New has
	// returned (a data race, and a no-op when the goroutine has not run yet).
	s.Sessions = scs.New()
	s.Sessions.Lifetime = cfg.SessionLifetime
	s.Sessions.Cookie.Name = "session"
	s.Sessions.Cookie.HttpOnly = true
	s.Sessions.Cookie.Secure = !cfg.IsLocal()
	s.Sessions.Cookie.SameSite = http.SameSiteLaxMode
	// A browser-session cookie unless the login asked to be remembered
	// (auth.Login calls RememberMe).
	s.Sessions.Cookie.Persist = false
	if db == nil {
		s.Sessions.Store = memstore.NewWithCleanupInterval(0)
	} else {
		var store *pgxstore.PostgresStore
		if o.setCleanup {
			store = pgxstore.NewWithCleanupInterval(db, o.sessionCleanup)
		} else {
			store = pgxstore.New(db) // deletes expired sessions every 5 minutes
		}
		s.Sessions.Store = store
		s.closers = append(s.closers, store.StopCleanup) // no-op when cleanup is off
	}

	s.Vite = vite.New(HotFile, public.Build, log)
	s.UI = newUI(s)
	return s
}

// SetQueue sets the River client, for services built before it existed
// (queue:work creates its client from the workers Boot registers).
func (s *Services) SetQueue(q *river.Client[pgx.Tx]) {
	s.Queue = q
	s.Events.SetQueue(q)
	s.Broadcast.SetQueue(q)
}

// hubReadyTimeout bounds how long StartHub waits for the first LISTEN.
const hubReadyTimeout = 10 * time.Second

// StartHub runs the broadcast hub until ctx is cancelled or Close is called,
// and waits until it listens. New does not start it, because route:list
// builds services without a database.
func (s *Services) StartHub(ctx context.Context) error {
	if s.DB == nil {
		return errors.New("services: StartHub needs a database")
	}
	if s.Hub != nil {
		return errors.New("services: hub already started")
	}
	h := broadcast.NewHub(s.DB, s.Log)
	ctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		if err := h.Run(ctx); err != nil {
			s.Log.Error("broadcast hub stopped", "err", err)
		}
	}()
	stop := sync.OnceFunc(func() { cancel(); <-done })

	timer := time.NewTimer(hubReadyTimeout)
	defer timer.Stop()
	select {
	case <-h.Ready():
	case <-done:
		cancel()
		return fmt.Errorf("services: broadcast hub stopped before ready: %w", context.Cause(ctx))
	case <-timer.C:
		stop()
		return fmt.Errorf("services: broadcast hub not ready after %s", hubReadyTimeout)
	}
	s.Hub, s.stopHub = h, stop
	s.closers = append(s.closers, stop)
	return nil
}

// StopHub stops the hub started by StartHub and waits for it; every open
// subscription ends with broadcast.ErrHubStopped. It is safe to call more
// than once, and does nothing if the hub was never started.
func (s *Services) StopHub() {
	if s.stopHub != nil {
		s.stopHub()
	}
}

// Close stops background work started by New and StartHub. It does not close DB or Queue;
// whoever opened them closes them.
func (s *Services) Close() {
	for _, c := range s.closers {
		c()
	}
	s.closers = nil
}
