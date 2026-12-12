// Package events holds the app's event types. Listeners are wired in
// register.go.
package events

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"strconv"
	"time"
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

// BroadcastAs sends the notification as JSON. The id is random per
// notification, so a client can drop one it already has when a reconnect
// replays it.
func (e NotificationSent) BroadcastAs() (string, string, error) {
	id := make([]byte, 16)
	_, _ = rand.Read(id) // never fails (crypto/rand.Read)
	b, err := json.Marshal(struct {
		ID      string `json:"id"`
		Message string `json:"message"`
		At      string `json:"at"`
	}{hex.EncodeToString(id), e.Message, time.Now().UTC().Format(time.RFC3339)})
	if err != nil {
		return "", "", err
	}
	return "notification", string(b), nil
}
