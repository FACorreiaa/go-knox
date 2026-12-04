package commands

import (
	"github.com/riverqueue/river"

	"app/jobs"
	"app/services"
)

// Workers is every River worker: the jobs, then one per queued event
// listener. Boot must already have registered the listeners on s.Events.
func Workers(s *services.Services, d jobs.Deps) *river.Workers {
	w := jobs.All(d)
	s.Events.AddWorkers(w)
	return w
}
