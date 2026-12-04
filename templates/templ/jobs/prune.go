package jobs

import (
	"context"
	"fmt"

	"github.com/riverqueue/river"
)

// PruneResetTokensArgs has no fields; the job sweeps expired reset tokens.
type PruneResetTokensArgs struct{}

func (PruneResetTokensArgs) Kind() string { return "prune_reset_tokens" }

// PruneResetTokensWorker deletes reset tokens older than their lifetime.
type PruneResetTokensWorker struct {
	river.WorkerDefaults[PruneResetTokensArgs]
	Deps Deps
}

func (w *PruneResetTokensWorker) Work(ctx context.Context, _ *river.Job[PruneResetTokensArgs]) error {
	_, err := w.Deps.DB.Exec(ctx, `DELETE FROM password_reset_tokens WHERE created_at < now() - interval '60 minutes'`)
	if err != nil {
		return fmt.Errorf("prune reset tokens: %w", err)
	}
	return nil
}
