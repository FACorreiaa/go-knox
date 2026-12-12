package dashboard

import (
	"context"
	"fmt"

	"app/internal/broadcast"
	"app/services"
)

// StreamURL returns the URL of user userID's private stream, starting after
// the newest message so nothing older is replayed. Every UI's dashboard page
// points its notifications at it.
func StreamURL(ctx context.Context, s *services.Services, userID int64) (string, error) {
	last, err := broadcast.LastID(ctx, s.DB)
	if err != nil {
		return "", fmt.Errorf("dashboard: last broadcast id: %w", err)
	}
	return fmt.Sprintf("/broadcast?channels=user.%d&last_event_id=%d", userID, last), nil
}
