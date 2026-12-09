package commands

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"

	"app/config"
	"app/database"
	"app/internal/mail"
	"app/jobs"
	"app/services"
)

// Work runs the River workers and the periodic schedule until ctx is cancelled.
type Work struct {
	Config config.Config
	Log    *slog.Logger

	// Boot registers the event listeners on the services before the workers
	// are built (bootstrap.Boot). Required: without it no queued listener
	// has a worker.
	Boot func(*services.Services)

	// Workers and PeriodicJobs default to Workers(...) and Schedule(). Tests set them.
	Workers      *river.Workers
	PeriodicJobs []*river.PeriodicJob
}

func (*Work) Name() string        { return "queue:work" }
func (*Work) Description() string { return "Run the queue workers and the job schedule" }

func (c *Work) Run(ctx context.Context, _ []string) error {
	if c.Boot == nil {
		return errors.New("queue:work: Boot is nil; set it to bootstrap.Boot so queued listeners get workers")
	}
	pool, err := database.Connect(ctx, c.Config.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()

	s := services.New(c.Config, pool, nil, c.Log)
	defer s.Close()
	c.Boot(s)

	workers, periodic := c.Workers, c.PeriodicJobs
	if workers == nil {
		mailer, err := mail.FromConfig(c.Config, c.Log)
		if err != nil {
			return err
		}
		workers = Workers(s, jobs.Deps{Config: c.Config, DB: pool, Mail: mailer, Log: c.Log})
	}
	if periodic == nil {
		periodic = Schedule()
	}

	client, err := river.NewClient(riverpgxv5.New(pool), &river.Config{
		Queues:       map[string]river.QueueConfig{river.QueueDefault: {MaxWorkers: 10}},
		Workers:      workers,
		PeriodicJobs: periodic,
		Logger:       c.Log,
	})
	if err != nil {
		return fmt.Errorf("river client: %w", err)
	}
	s.SetQueue(client)
	// Start gets a context that ignores ctx's cancellation: cancelling the
	// context given to Start is an abrupt shutdown in River, which would cancel
	// in-flight jobs and leave Stop nothing to drain.
	if err := client.Start(context.WithoutCancel(ctx)); err != nil {
		return fmt.Errorf("start queue: %w", err)
	}
	c.Log.Info("queue:work started")

	<-ctx.Done()
	c.Log.Info("queue:work stopping")

	// ctx is done; use a fresh one so jobs in flight get 10s to finish.
	stopCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := client.Stop(stopCtx); err != nil {
		c.Log.Warn("queue:work did not stop in time, cancelling jobs", "error", err)
		cancelCtx, cancel2 := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel2()
		if err := client.StopAndCancel(cancelCtx); err != nil {
			return fmt.Errorf("stop queue: %w", err)
		}
	}
	c.Log.Info("queue:work stopped")
	return nil
}
