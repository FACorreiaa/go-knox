package commands

import (
	"time"

	"github.com/riverqueue/river"

	"app/jobs"
)

// Schedule lists the periodic jobs queue:work runs. Add new ones here by hand.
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
			nil,
		),
		river.NewPeriodicJob(
			river.PeriodicInterval(24*time.Hour),
			func() (river.JobArgs, *river.InsertOpts) { return jobs.PruneTokensArgs{}, nil },
			nil,
		),
	}
}
