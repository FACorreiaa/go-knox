package workflows

import (
	"context"
	"errors"

	"github.com/dbos-inc/dbos-transact-golang/dbos"

	"app/jobs"
	"app/models"
	"app/services"
)

type OnboardingInput struct {
	UserID int64 `json:"user_id"`
}

type OnboardingResult struct {
	Reminded bool `json:"reminded"`
}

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
		// At least once: a crash after the insert commits but before DBOS
		// records the step runs it again, and the user gets a second mail.
		_, err := dbos.RunAsStep(ctx, func(ctx context.Context) (int64, error) {
			res, err := s.Queue.Insert(ctx, jobs.SendVerificationEmailArgs{UserID: in.UserID}, nil)
			if err != nil {
				return 0, err
			}
			return res.Job.ID, nil
		}, dbos.WithStepName("send_verification"))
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
			_, err = s.Queue.Insert(ctx, jobs.SendVerificationEmailArgs{UserID: in.UserID, Reminder: true}, nil)
			return err == nil, err
		}, dbos.WithStepName("remind_if_unverified"))
		if err != nil {
			return OnboardingResult{}, err
		}
		return OnboardingResult{Reminded: reminded}, nil
	}
}
