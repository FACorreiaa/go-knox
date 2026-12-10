// Package workflows holds the app's durable workflows, run by DBOS on the
// worker (queue:work) and enqueued through services.Services.Workflows.
package workflows

import "strconv"

// Workflow names are recorded with every workflow in the database, so a
// rename strands the workflows already started under the old name.
const (
	AppName    = "app"       // DBOS application name
	Schema     = "dbos"      // DBOS system schema, created by migrate
	ExecutorID = "worker"    // a restarted worker recovers this executor's workflows
	Queue      = "workflows" // the queue every workflow is enqueued on
	Onboarding = "onboarding"
)

// OnboardingID is the workflow ID of a user's onboarding, one per user.
func OnboardingID(userID int64) string {
	return "onboarding-" + strconv.FormatInt(userID, 10)
}
