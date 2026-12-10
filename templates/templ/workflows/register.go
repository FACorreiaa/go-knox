package workflows

import (
	"github.com/dbos-inc/dbos-transact-golang/dbos"

	"app/services"
)

// Register is the one list of workflows. It registers the queue and every
// workflow under its name from names.go, and must run before dbos.Launch.
func Register(ctx dbos.Context, s *services.Services) error {
	if _, err := dbos.RegisterQueue(ctx, Queue, dbos.WithWorkerConcurrency(10)); err != nil {
		return err
	}
	dbos.RegisterWorkflow(ctx, OnboardingWorkflow(s), dbos.WithWorkflowName(Onboarding))
	return nil
}
