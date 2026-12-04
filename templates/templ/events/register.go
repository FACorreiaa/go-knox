package events

import (
	"context"

	ievents "app/internal/events"
	"app/jobs"
	"app/services"
)

// Register is the one list of every listener, wired by hand.
func Register(d *ievents.Dispatcher, s *services.Services) {
	ievents.Listen(d, func(ctx context.Context, e UserRegistered) error {
		s.Log.InfoContext(ctx, "user registered", "user_id", e.UserID)
		return nil
	})
	ievents.ListenQueued(d, "send_verification_email", func(ctx context.Context, e UserRegistered) error {
		_, err := s.Queue.Insert(ctx, jobs.SendVerificationEmailArgs{UserID: e.UserID}, nil)
		return err
	})
}
