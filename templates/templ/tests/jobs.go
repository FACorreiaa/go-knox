package tests

import (
	"context"
	"sync"
	"time"

	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"

	"app/commands"
	"app/internal/mail"
	"app/jobs"
)

// FakeMailer records messages instead of sending them. Safe for concurrent use.
type FakeMailer struct {
	mu   sync.Mutex
	sent []mail.Message
}

func (f *FakeMailer) Send(_ context.Context, m mail.Message) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sent = append(f.sent, m)
	return nil
}

// Sent returns a copy of the messages sent so far.
func (f *FakeMailer) Sent() []mail.Message {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]mail.Message(nil), f.sent...)
}

// Mail returns this client's FakeMailer, the one DrainJobs gives workers.
func (c *Client) Mail() *FakeMailer { return c.mail }

// DrainJobs runs the queued jobs: it starts a River client with every worker
// on the test pool, waits until no job is available, running or retryable and
// due, then stops it. It fails the test after 10 seconds. Workers get the
// client's services config, so changes made through WithServices reach them.
func (c *Client) DrainJobs() {
	c.t.Helper()
	ctx := context.Background()
	client, err := river.NewClient(riverpgxv5.New(c.pool), &river.Config{
		Queues:            map[string]river.QueueConfig{river.QueueDefault: {MaxWorkers: 5}},
		Workers:           commands.Workers(c.svc, jobs.Deps{Config: c.svc.Config, DB: c.pool, Mail: c.mail, Log: c.log}),
		FetchCooldown:     10 * time.Millisecond,
		FetchPollInterval: 10 * time.Millisecond,
		Logger:            c.log,
	})
	if err != nil {
		c.t.Fatalf("DrainJobs: river client: %v", err)
	}
	if err := client.Start(ctx); err != nil {
		c.t.Fatalf("DrainJobs: start: %v", err)
	}
	defer func() {
		stopCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := client.Stop(stopCtx); err != nil {
			c.t.Errorf("DrainJobs: stop: %v", err)
		}
	}()

	deadline := time.Now().Add(10 * time.Second)
	for {
		var pending int
		err := c.pool.QueryRow(ctx, `SELECT count(*) FROM river_job
			WHERE state IN ('available', 'running', 'retryable') AND scheduled_at <= now()`).Scan(&pending)
		if err != nil {
			c.t.Fatalf("DrainJobs: %v", err)
		}
		if pending == 0 {
			return
		}
		if time.Now().After(deadline) {
			c.t.Fatalf("DrainJobs: %d jobs still pending after 10s", pending)
		}
		time.Sleep(20 * time.Millisecond)
	}
}
