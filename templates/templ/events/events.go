// Package events holds the app's event types. Listeners are wired in
// register.go.
package events

import (
	"context"
	"strconv"
	"strings"
	"time"

	"app/views/components"
)

// UserRegistered is dispatched once a new user row has been created.
type UserRegistered struct {
	UserID int64 `json:"user_id"`
}

// NotificationSent is broadcast to one user's private channel and shown live
// on their dashboard.
type NotificationSent struct {
	UserID  int64
	Message string
}

// BroadcastOn is the user's private channel.
func (e NotificationSent) BroadcastOn() []string {
	return []string{"user." + strconv.FormatInt(e.UserID, 10)}
}

// BroadcastAs renders the notification fragment htmx swaps into the list.
func (e NotificationSent) BroadcastAs() (string, string, error) {
	var b strings.Builder
	if err := components.Notification(e.Message, time.Now()).Render(context.Background(), &b); err != nil {
		return "", "", err
	}
	return "notification", b.String(), nil
}
