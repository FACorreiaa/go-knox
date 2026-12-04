package commands

import (
	"time"

	"github.com/riverqueue/river"

	"app/jobs"
)

// Schedule lists the periodic jobs queue:work runs. Add new ones here by hand.
// RunOnStart runs each once when queue:work starts, so a worker restarted
// more often than a job's interval still runs it.
func Schedule() []*river.PeriodicJob {
	return []*river.PeriodicJob{
		river.NewPeriodicJob(
			river.PeriodicInterval(time.Hour),
			func() (river.JobArgs, *river.InsertOpts) { return jobs.InspireArgs{}, nil },
			&river.PeriodicJobOpts{RunOnStart: true},
		),
		river.NewPeriodicJob(
			river.PeriodicInterval(time.Hour),
			func() (river.JobArgs, *river.InsertOpts) { return jobs.PruneResetTokensArgs{}, nil },
			&river.PeriodicJobOpts{RunOnStart: true},
		),
		river.NewPeriodicJob(
			river.PeriodicInterval(24*time.Hour),
			func() (river.JobArgs, *river.InsertOpts) { return jobs.PruneTokensArgs{}, nil },
			&river.PeriodicJobOpts{RunOnStart: true},
		),
		river.NewPeriodicJob(
			river.PeriodicInterval(10*time.Minute),
			func() (river.JobArgs, *river.InsertOpts) { return jobs.PruneBroadcastsArgs{}, nil },
			&river.PeriodicJobOpts{RunOnStart: true},
		),
	}
}
