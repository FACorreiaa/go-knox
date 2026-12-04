// Package events holds the app's event types. Listeners are wired in
// register.go.
package events

// UserRegistered is dispatched once a new user row has been created.
type UserRegistered struct {
	UserID int64 `json:"user_id"`
}
