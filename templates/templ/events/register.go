package events

import (
	"context"

	ievents "app/internal/events"
	"app/services"
	"app/workflows"
)

// Register is the one list of every listener, wired by hand.
func Register(d *ievents.Dispatcher, s *services.Services) {
	ievents.Listen(d, func(ctx context.Context, e UserRegistered) error {
		s.Log.InfoContext(ctx, "user registered", "user_id", e.UserID)
		return nil
	})
	// The onboarding workflow sends the verification mail, then a reminder.
	ievents.ListenQueued(d, "start_onboarding", func(_ context.Context, e UserRegistered) error {
		return workflows.StartOnboarding(s.Workflows, s.Config.WorkflowVersion, e.UserID)
	})
}
