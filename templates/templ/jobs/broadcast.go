package jobs

import (
	"context"
	"fmt"

	"github.com/riverqueue/river"

	"app/internal/broadcast"
)

// BroadcastWorker publishes the message a committed transaction queued with
// Broadcaster.SendTx.
type BroadcastWorker struct {
	river.WorkerDefaults[broadcast.SendArgs]
	Deps Deps
}

func (w *BroadcastWorker) Work(ctx context.Context, job *river.Job[broadcast.SendArgs]) error {
	a := job.Args
	return broadcast.New(w.Deps.DB, nil).To(a.Channels...).Send(ctx, a.Event, a.Data)
}

// PruneBroadcastsArgs has no fields; the job deletes old broadcast rows.
type PruneBroadcastsArgs struct{}

func (PruneBroadcastsArgs) Kind() string { return "broadcasts:prune" }

// PruneBroadcastsWorker deletes broadcasts older than Config.BroadcastRetention.
type PruneBroadcastsWorker struct {
	river.WorkerDefaults[PruneBroadcastsArgs]
	Deps Deps
}

func (w *PruneBroadcastsWorker) Work(ctx context.Context, _ *river.Job[PruneBroadcastsArgs]) error {
	if _, err := broadcast.Prune(ctx, w.Deps.DB, w.Deps.Config.BroadcastRetention); err != nil {
		return fmt.Errorf("prune broadcasts: %w", err)
	}
	return nil
}
