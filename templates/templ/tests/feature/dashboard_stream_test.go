package feature_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"testing"
	"time"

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
		AssertSee(`x-data="notifications"`).
		AssertSee(fmt.Sprintf(`data-stream="/broadcast?channels=user.%d&amp;last_event_id=%d"`, u.ID, last))
}

func TestWelcomeHasNoStream(t *testing.T) {
	c := tests.New(t)
	c.Get("/").AssertOK().AssertDontSee("data-stream").AssertDontSee(`x-data="notifications"`)
}

// notification is the JSON payload of a "notification" event.
type notification struct {
	ID      string `json:"id"`
	Message string `json:"message"`
	At      string `json:"at"`
}

func parseNotification(t *testing.T, ev tests.Event) notification {
	t.Helper()
	if ev.Event != "notification" {
		t.Fatalf("event = %q, want notification", ev.Event)
	}
	var n notification
	if err := json.Unmarshal([]byte(ev.Data), &n); err != nil {
		t.Fatalf("data %q is not JSON: %v", ev.Data, err)
	}
	return n
}

func TestNotificationBroadcastIsJSON(t *testing.T) {
	c, _ := streamClient(t, 0)
	u := createUser(t, verified)
	tests.LoginAs(c, u, false)
	st := c.Stream("/broadcast?channels=user." + strconv.FormatInt(u.ID, 10))
	c.PostForm("/dashboard/notify", nil).AssertStatus(http.StatusNoContent)
	n := parseNotification(t, nextEvent(t, st))
	if n.ID == "" {
		t.Errorf("id is empty: %+v", n)
	}
	if n.Message != "Test notification" {
		t.Errorf("message = %q, want Test notification", n.Message)
	}
	if _, err := time.Parse(time.RFC3339, n.At); err != nil {
		t.Errorf("at %q is not RFC 3339: %v", n.At, err)
	}
}

// Replay sends the stored payload as sent, so a client can de-duplicate a
// replayed notification by its id; two notifications have different ids.
func TestNotificationReplayKeepsID(t *testing.T) {
	c, _ := streamClient(t, 0)
	u := createUser(t, verified)
	tests.LoginAs(c, u, false)
	path := "/broadcast?channels=user." + strconv.FormatInt(u.ID, 10)
	live := c.Stream(path)
	c.PostForm("/dashboard/notify", nil).AssertStatus(http.StatusNoContent)
	c.PostForm("/dashboard/notify", nil).AssertStatus(http.StatusNoContent)
	first := parseNotification(t, nextEvent(t, live))
	second := parseNotification(t, nextEvent(t, live))
	if first.ID == second.ID {
		t.Fatalf("two notifications share id %q", first.ID)
	}
	replay := c.Stream(path + "&last_event_id=0")
	if got := parseNotification(t, nextEvent(t, replay)); got != first {
		t.Fatalf("replayed %+v, want %+v", got, first)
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
