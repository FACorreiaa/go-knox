package workflows

import (
	"github.com/dbos-inc/dbos-transact-golang/dbos"

	"app/services"
)

// Register is the one list of workflows. It registers the queue and every
// workflow under its name from names.go, and must run before dbos.Launch.
//
// The queue has no worker concurrency limit: a workflow in dbos.Sleep keeps
// its slot for the whole sleep, so a limit of n would hold every onboarding
// after the first n ENQUEUED, without its first mail, for up to
// ONBOARDING_REMINDER_AFTER. A sleeper costs a goroutine and a timer.
func Register(ctx dbos.Context, s *services.Services) error {
	if _, err := dbos.RegisterQueue(ctx, Queue); err != nil {
		return err
	}
	dbos.RegisterWorkflow(ctx, OnboardingWorkflow(s), dbos.WithWorkflowName(Onboarding))
	return nil
}
