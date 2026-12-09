package broadcast_test

import (
	"context"
	"strconv"
	"testing"

	"app/internal/broadcast"
	"app/models"
)

func TestAuthorize(t *testing.T) {
	called := 0
	c := broadcast.NewChannels()
	c.Public("announcements")
	c.Private("user.{id}", func(_ context.Context, u *models.User, p broadcast.Params) bool {
		called++
		return strconv.FormatInt(u.ID, 10) == p["id"]
	})
	user := &models.User{ID: 1}

	tests := []struct {
		name    string
		u       *models.User
		channel string
		want    bool
		calls   int
	}{
		{"public guest", nil, "announcements", true, 0},
		{"public user", user, "announcements", true, 0},
		{"private own id", user, "user.1", true, 1},
		{"private other id", user, "user.2", false, 1},
		{"private guest", nil, "user.1", false, 0},
		{"unknown channel", user, "other", false, 0},
		{"extra segment", user, "user.1.extra", false, 0},
		{"empty segment", user, "user.", false, 0},
		{"invalid name", user, "user 1", false, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			called = 0
			if got := c.Authorize(context.Background(), tt.u, tt.channel); got != tt.want {
				t.Errorf("Authorize(%q) = %v, want %v", tt.channel, got, tt.want)
			}
			if called != tt.calls {
				t.Errorf("fn called %d times, want %d", called, tt.calls)
			}
		})
	}
}

func TestFirstRegisteredMatchWins(t *testing.T) {
	c := broadcast.NewChannels()
	c.Private("room.{id}", func(context.Context, *models.User, broadcast.Params) bool { return false })
	c.Public("room.lobby")
	if c.Authorize(context.Background(), &models.User{ID: 1}, "room.lobby") {
		t.Error("first registered pattern should win")
	}
}

func TestDuplicatePatternPanics(t *testing.T) {
	c := broadcast.NewChannels()
	c.Public("announcements")
	mustPanic(t, func() { c.Public("announcements") })
	mustPanic(t, func() {
		c.Private("announcements", func(context.Context, *models.User, broadcast.Params) bool { return true })
	})
}

func TestInvalidPatternPanics(t *testing.T) {
	c := broadcast.NewChannels()
	mustPanic(t, func() { c.Public("bad name") })
	mustPanic(t, func() { c.Public("a..b") })
	mustPanic(t, func() { c.Public("") })
	mustPanic(t, func() { c.Public("user.{}") })
	c.Public("ok.{id}")
}

func mustPanic(t *testing.T, f func()) {
	t.Helper()
	defer func() {
		if recover() == nil {
			t.Error("expected panic")
		}
	}()
	f()
}
