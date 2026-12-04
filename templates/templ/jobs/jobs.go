// Package jobs holds the River job args and workers. All is the one explicit
// list of workers; add a new worker there by hand.
package jobs

import (
	"log/slog"

	"github.com/riverqueue/river"
)

// All returns every worker, for river.Config.Workers in queue:work.
func All(log *slog.Logger) *river.Workers {
	w := river.NewWorkers()
	river.AddWorker(w, &ExampleWorker{Log: log})
	river.AddWorker(w, &InspireWorker{Log: log})
	return w
}
