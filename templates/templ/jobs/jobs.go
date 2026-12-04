// Package jobs holds the River job args and workers. All is the one explicit
// list of workers; add a new worker there by hand.
//
// jobs must not import services: handlers import both, and services is where
// handlers get their dependencies. Workers take what they need through Deps.
package jobs

import (
	"log/slog"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"

	"app/config"
	"app/internal/mail"
)

// Deps is what workers may use. Mail is only ever sent from workers.
type Deps struct {
	Config config.Config
	DB     *pgxpool.Pool
	Mail   mail.Mailer
	Log    *slog.Logger
}

// All returns every worker, for river.Config.Workers in queue:work.
func All(d Deps) *river.Workers {
	w := river.NewWorkers()
	river.AddWorker(w, &ExampleWorker{Log: d.Log})
	river.AddWorker(w, &InspireWorker{Log: d.Log})
	river.AddWorker(w, &SendVerificationEmailWorker{Deps: d})
	river.AddWorker(w, &SendPasswordResetWorker{Deps: d})
	river.AddWorker(w, &PruneResetTokensWorker{Deps: d})
	river.AddWorker(w, &PruneTokensWorker{Deps: d})
	river.AddWorker(w, &BroadcastWorker{Deps: d})
	river.AddWorker(w, &PruneBroadcastsWorker{Deps: d})
	return w
}
