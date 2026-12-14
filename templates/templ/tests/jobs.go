package tests

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/dbos-inc/dbos-transact-golang/dbos"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"

	"app/commands"
	"app/internal/mail"
	"app/jobs"
	"app/workflows"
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
// on the test pool, waits until no job is available or running and no
// retryable job is due, then stops it. It fails the test after 10 seconds.
// Workers get the client's services config, so changes made through
// WithServices reach them.
//
// An available job counts even when its scheduled_at is still ahead of the
// database clock: River stamps scheduled_at with the inserting process's
// clock, and a database clock a little behind (a Docker VM under load) would
// otherwise make a fresh job look drained. A job that errored and is waiting
// for a later retry does not count; logFailedJobs logs it instead, so a test
// that then finds nothing sent says why.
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
			WHERE state IN ('available', 'running')
			   OR (state = 'retryable' AND scheduled_at <= now())`).Scan(&pending)
		if err != nil {
			c.t.Fatalf("DrainJobs: %v", err)
		}
		if pending == 0 {
			c.logFailedJobs(ctx)
			return
		}
		if time.Now().After(deadline) {
			c.t.Fatalf("DrainJobs: %d jobs still pending after 10s", pending)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// logFailedJobs logs every job that recorded an error. River logs job errors
// at Info, below the test logger's Warn, so this is where they show up.
func (c *Client) logFailedJobs(ctx context.Context) {
	rows, err := c.pool.Query(ctx, `SELECT id, kind, state, attempt, errors[array_upper(errors, 1)]->>'error'
		FROM river_job WHERE errors IS NOT NULL ORDER BY id`)
	if err != nil {
		c.t.Logf("DrainJobs: listing failed jobs: %v", err)
		return
	}
	defer rows.Close()
	for rows.Next() {
		var (
			id          int64
			kind, state string
			attempt     int
			lastErr     *string
		)
		if err := rows.Scan(&id, &kind, &state, &attempt, &lastErr); err != nil {
			c.t.Logf("DrainJobs: listing failed jobs: %v", err)
			return
		}
		msg := ""
		if lastErr != nil {
			msg = *lastErr
		}
		c.t.Logf("DrainJobs: job %d (%s) is %s after %d attempts: %s", id, kind, state, attempt, msg)
	}
}

// StartWorkflows builds and launches a workflows worker on the client's
// services, and points services.Workflows at it. The worker shuts down when
// the test ends, before the tables are truncated.
func (c *Client) StartWorkflows() {
	c.t.Helper()
	w, err := workflows.NewWorker(context.Background(), c.svc)
	if err != nil {
		c.t.Fatalf("StartWorkflows: %v", err)
	}
	if err := dbos.Launch(w); err != nil {
		_ = dbos.Shutdown(w, 5*time.Second)
		c.t.Fatalf("StartWorkflows: launch: %v", err)
	}
	c.t.Cleanup(func() {
		if err := dbos.Shutdown(w, 5*time.Second); err != nil {
			c.t.Errorf("StartWorkflows: shutdown: %v", err)
		}
	})
	c.svc.Workflows = w
}

// WaitWorkflow polls the workflow every 20ms until it is SUCCESS, ERROR or
// CANCELLED, and returns its status and result (zero unless SUCCESS). On
// ERROR or CANCELLED it logs the workflow's error. It fails the test after
// 15 seconds.
func WaitWorkflow[R any](t *testing.T, id string) (dbos.WorkflowStatus, R) {
	t.Helper()
	var zero R
	h, err := dbos.RetrieveWorkflow[R](workflowsClient(t), id)
	if err != nil {
		t.Fatalf("WaitWorkflow %s: %v", id, err)
	}
	deadline := time.Now().Add(15 * time.Second)
	for {
		st, err := h.GetStatus()
		if err != nil {
			t.Fatalf("WaitWorkflow %s: %v", id, err)
		}
		switch st.Status {
		case dbos.WorkflowStatusSuccess:
			res, err := h.GetResult()
			if err != nil {
				t.Fatalf("WaitWorkflow %s: result: %v", id, err)
			}
			return st, res
		case dbos.WorkflowStatusError, dbos.WorkflowStatusCancelled:
			// GetStatus leaves st.Error nil; the result carries the error.
			_, err := h.GetResult()
			t.Logf("WaitWorkflow %s: %s: %v", id, st.Status, err)
			return st, zero
		}
		if time.Now().After(deadline) {
			t.Fatalf("WaitWorkflow %s: still %s after 15s", id, st.Status)
		}
		time.Sleep(20 * time.Millisecond)
	}
}
