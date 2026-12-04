package jobs

import (
	"context"
	"log/slog"

	"github.com/riverqueue/river"
)

// ExampleArgs is enqueued by the welcome page's ping button.
type ExampleArgs struct {
	Message string `json:"message"`
}

func (ExampleArgs) Kind() string { return "example" }

// ExampleWorker logs the message.
type ExampleWorker struct {
	river.WorkerDefaults[ExampleArgs]
	Log *slog.Logger
}

func (w *ExampleWorker) Work(_ context.Context, job *river.Job[ExampleArgs]) error {
	w.Log.Info("example job", "message", job.Args.Message)
	return nil
}
