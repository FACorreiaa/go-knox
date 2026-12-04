// Package services holds the long-lived dependencies handlers use. Every
// field is built here, by hand, and passed down explicitly.
package services

import (
	"io"
	"log/slog"
	"net/http"
	"time"

	"github.com/alexedwards/scs/pgxstore"
	"github.com/alexedwards/scs/v2"
	"github.com/alexedwards/scs/v2/memstore"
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

	closers []func()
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
	s := &Services{Config: cfg, DB: db, Queue: queue, Log: log, Broadcast: b, Events: events.New(queue, b, log)}

	s.Sessions = scs.New()
	// scs.New starts a cleanup goroutine for its default in-memory store;
	// stop it, since the store is replaced below.
	if m, ok := s.Sessions.Store.(*memstore.MemStore); ok {
		m.StopCleanup()
	}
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
	return s
}

// SetQueue sets the River client, for services built before it existed
// (queue:work creates its client from the workers Boot registers).
func (s *Services) SetQueue(q *river.Client[pgx.Tx]) {
	s.Queue = q
	s.Events.SetQueue(q)
	s.Broadcast.SetQueue(q)
}

// Close stops background work started by New. It does not close DB or Queue;
// whoever opened them closes them.
func (s *Services) Close() {
	for _, c := range s.closers {
		c()
	}
	s.closers = nil
}
