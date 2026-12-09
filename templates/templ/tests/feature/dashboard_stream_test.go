package feature_test

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"testing"

	"app/tests"
)

func TestDashboardStreamURLCarriesCursor(t *testing.T) {
	c, s := streamClient(t, 0)
	u := createUser(t, verified)
	send(t, s, "announcements", "notice", "one")
	last := send(t, s, "announcements", "notice", "two")
	tests.LoginAs(c, u, false)
	c.Get("/dashboard").
		AssertOK().
		AssertSee(`hx-ext="sse"`).
		AssertSee(fmt.Sprintf(`sse-connect="/broadcast?channels=user.%d&amp;last_event_id=%d"`, u.ID, last))
}

func TestWelcomeHasNoStream(t *testing.T) {
	c := tests.New(t)
	c.Get("/").AssertOK().AssertDontSee("sse-connect")
}

func TestNotifyBroadcastsToOwnChannel(t *testing.T) {
	c, _ := streamClient(t, 0)
	u := createUser(t, verified)
	tests.LoginAs(c, u, false)
	st := c.Stream("/broadcast?channels=user." + strconv.FormatInt(u.ID, 10))
	c.PostForm("/dashboard/notify", nil).AssertStatus(http.StatusNoContent)
	ev := nextEvent(t, st)
	if ev.Event != "notification" {
		t.Fatalf("event = %q, want notification", ev.Event)
	}
	if !strings.Contains(ev.Data, "Test notification") {
		t.Fatalf("data = %q", ev.Data)
	}
}

// Each user gets 10 test notifications a minute; another user has their own.
func TestNotifyThrottledPerUser(t *testing.T) {
	c := tests.New(t)
	tests.LoginAs(c, createUser(t, verified), false)
	for i := range 10 {
		if res := c.PostForm("/dashboard/notify", nil); res.Code != http.StatusNoContent {
			t.Fatalf("notify %d: status %d, want 204", i+1, res.Code)
		}
	}
	c.PostForm("/dashboard/notify", nil).AssertStatus(http.StatusTooManyRequests)
	tests.LoginAs(c, createUser(t, verified), false)
	c.PostForm("/dashboard/notify", nil).AssertStatus(http.StatusNoContent)
}

func TestNotifyRequiresAuth(t *testing.T) {
	c := tests.New(t)
	res := c.PostForm("/dashboard/notify", nil)
	assertRedirect(t, res, "/login")
}
