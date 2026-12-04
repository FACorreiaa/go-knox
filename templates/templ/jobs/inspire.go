package jobs

import (
	"context"
	"log/slog"
	"math/rand/v2"

	"github.com/riverqueue/river"

	"app/internal/quotes"
)

// InspireArgs is the hourly periodic job (see commands.Schedule).
type InspireArgs struct{}

func (InspireArgs) Kind() string { return "inspire" }

// InspireWorker logs a random quote.
type InspireWorker struct {
	river.WorkerDefaults[InspireArgs]
	Log *slog.Logger
}

func (w *InspireWorker) Work(_ context.Context, _ *river.Job[InspireArgs]) error {
	w.Log.Info("inspire", "quote", quotes.Quote(rand.IntN(quotes.Count())))
	return nil
}
