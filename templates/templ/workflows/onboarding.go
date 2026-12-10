package workflows

import (
	"context"
	"errors"
	"time"

	"github.com/dbos-inc/dbos-transact-golang/dbos"
	"github.com/riverqueue/river"

	"app/jobs"
	"app/models"
	"app/services"
)

// OnboardingInput is the onboarding workflow's input, stored with the run.
type OnboardingInput struct {
	UserID int64 `json:"user_id"`
}

// OnboardingResult is the onboarding workflow's result. Reminded reports
// whether the reminder was queued: false when the user had verified or was
// deleted by then.
type OnboardingResult struct {
	Reminded bool `json:"reminded"`
}

// A step that fails is retried up to stepMaxRetries times, waiting
// stepBaseInterval, then twice as long each time (1s, 2s, 4s, 8s, 16s), so a
// short database outage does not fail the onboarding. A step that still
// fails ends the workflow in ERROR, and a repeat StartOnboarding returns that
// run as is: the user then needs the resend-verification button.
const (
	stepMaxRetries    = 5
	stepBaseInterval  = time.Second
	stepBackoffFactor = 2
	stepMaxInterval   = 16 * time.Second
)

func stepOpts(name string) []dbos.StepOption {
	return []dbos.StepOption{
		dbos.WithStepName(name),
		dbos.WithStepMaxRetries(stepMaxRetries),
		dbos.WithStepBaseInterval(stepBaseInterval),
		dbos.WithStepBackoffFactor(stepBackoffFactor),
		dbos.WithStepMaxInterval(stepMaxInterval),
	}
}

// sendOnce makes a step's job insert unique by args (user and reminder flag),
// so a step run again after its insert committed (a retry, or a crash before
// DBOS recorded the step) finds the earlier job instead of adding a second.
// River enforces it only while that job is in a unique state (not yet
// cancelled or discarded, and completed ones until the job cleaner removes
// them, 24h by default). Plain inserts, such as the resend button's, carry no
// unique key and are never deduplicated.
var sendOnce = &river.InsertOpts{UniqueOpts: river.UniqueOpts{ByArgs: true}}

// StartOnboarding enqueues the user's onboarding under version. The ID is
// per user and an existing workflow is returned as is, so a repeat is a no-op.
func StartOnboarding(c dbos.Client, version string, userID int64) error {
	_, err := dbos.Enqueue[OnboardingResult](c, Queue, Onboarding, OnboardingInput{UserID: userID},
		dbos.WithEnqueueWorkflowID(OnboardingID(userID)),
		dbos.WithEnqueueApplicationVersion(version))
	return err
}

// OnboardingWorkflow mails the verification link, waits OnboardingReminderAfter, then
// sends a reminder if the user still exists and is unverified.
func OnboardingWorkflow(s *services.Services) dbos.Workflow[OnboardingInput, OnboardingResult] {
	return func(ctx dbos.Context, in OnboardingInput) (OnboardingResult, error) {
		// Both steps retry (stepOpts) and insert with sendOnce, so running
		// one again does not queue a second mail.
		_, err := dbos.RunAsStep(ctx, func(ctx context.Context) (int64, error) {
			res, err := s.Queue.Insert(ctx, jobs.SendVerificationEmailArgs{UserID: in.UserID}, sendOnce)
			if err != nil {
				return 0, err
			}
			return res.Job.ID, nil
		}, stepOpts("send_verification")...)
		if err != nil {
			return OnboardingResult{}, err
		}

		// An error here is usually shutdown; returning it leaves the workflow
		// PENDING, and the next worker resumes the remaining sleep.
		if _, err := dbos.Sleep(ctx, s.Config.OnboardingReminderAfter); err != nil {
			return OnboardingResult{}, err
		}

		reminded, err := dbos.RunAsStep(ctx, func(ctx context.Context) (bool, error) {
			u, err := models.FindUser(ctx, s.DB, in.UserID)
			if errors.Is(err, models.ErrNotFound) {
				return false, nil
			}
			if err != nil {
				return false, err
			}
			if u.EmailVerifiedAt != nil {
				return false, nil
			}
			_, err = s.Queue.Insert(ctx, jobs.SendVerificationEmailArgs{UserID: in.UserID, Reminder: true}, sendOnce)
			return err == nil, err
		}, stepOpts("remind_if_unverified")...)
		if err != nil {
			return OnboardingResult{}, err
		}
		return OnboardingResult{Reminded: reminded}, nil
	}
}
