package commands

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"

	"app/config"
	"app/database"
	"app/jobs"
)

// Work runs the River workers and the periodic schedule until ctx is cancelled.
type Work struct {
	Config config.Config
	Log    *slog.Logger
}

func (*Work) Name() string        { return "queue:work" }
func (*Work) Description() string { return "Run the queue workers and the job schedule" }

func (c *Work) Run(ctx context.Context, _ []string) error {
	pool, err := database.Connect(ctx, c.Config.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()

	client, err := river.NewClient(riverpgxv5.New(pool), &river.Config{
		Queues:       map[string]river.QueueConfig{river.QueueDefault: {MaxWorkers: 10}},
		Workers:      jobs.All(c.Log),
		PeriodicJobs: Schedule(),
		Logger:       c.Log,
	})
	if err != nil {
		return fmt.Errorf("river client: %w", err)
	}
	if err := client.Start(ctx); err != nil {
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
