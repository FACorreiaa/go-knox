package feature_test

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"app/internal/auth"
	"app/internal/broadcast"
	"app/services"
	"app/tests"
)

const fastHeartbeat = 50 * time.Millisecond

// streamClient returns a client and its services, with the heartbeat set to
// hb (0 keeps the 20s default, so no ping arrives during a test).
func streamClient(t *testing.T, hb time.Duration) (*tests.Client, *services.Services) {
	t.Helper()
	var svc *services.Services
	c := tests.New(t, tests.WithServices(func(s *services.Services) {
		svc = s
		if hb > 0 {
			s.Config.BroadcastHeartbeat = hb
		}
	}))
	return c, svc
}

func send(t *testing.T, s *services.Services, channel, event, data string) int64 {
	t.Helper()
	ctx := context.Background()
	if err := s.Broadcast.To(channel).Send(ctx, event, data); err != nil {
		t.Fatal(err)
	}
	id, err := broadcast.LastID(ctx, s.DB)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// preamble is the frame every stream starts with: the reconnect delay.
var preamble = tests.Event{Retry: "3000"}

// nextEvent returns the next frame that is neither a comment nor the
// preamble.
func nextEvent(t *testing.T, st *tests.Stream) tests.Event {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for {
		ev, ok := st.Next(time.Until(deadline))
		if !ok {
			t.Fatal("no event within 2s")
		}
		if ev.Comment == "" && ev != preamble {
			return ev
		}
	}
}

// firstFrame fails unless the next frame is want.
func firstFrame(t *testing.T, st *tests.Stream, want tests.Event) {
	t.Helper()
	if ev, ok := st.Next(2 * time.Second); !ok || ev != want {
		t.Fatalf("frame = %+v, %v; want %+v", ev, ok, want)
	}
}

// waitPing reads frames until a heartbeat arrives.
func waitPing(t *testing.T, st *tests.Stream) {
	t.Helper()
	deadline := time.Now().Add(time.Second)
	for {
		ev, ok := st.Next(time.Until(deadline))
		if !ok {
			t.Fatal("no ping within 1s")
		}
		if ev.Comment == "ping" {
			return
		}
	}
}

func TestStreamDeliversPublishedMessage(t *testing.T) {
	c, s := streamClient(t, 0)
	st := c.Stream("/broadcast?channels=announcements")
	id := send(t, s, "announcements", "notice", "hello")
	ev := nextEvent(t, st)
	want := tests.Event{ID: strconv.FormatInt(id, 10), Event: "notice", Data: "hello"}
	if ev != want {
		t.Fatalf("event = %+v, want %+v", ev, want)
	}
}

func TestStreamHeaders(t *testing.T) {
	c, _ := streamClient(t, 0)
	st := c.Stream("/broadcast?channels=announcements")
	for k, v := range map[string]string{
		"Content-Type":      "text/event-stream",
		"Cache-Control":     "no-cache",
		"X-Accel-Buffering": "no",
	} {
		if got := st.Header.Get(k); got != v {
			t.Errorf("%s = %q, want %q", k, got, v)
		}
	}
}

func TestStreamMultilineData(t *testing.T) {
	c, s := streamClient(t, 0)
	st := c.Stream("/broadcast?channels=announcements")
	send(t, s, "announcements", "notice", "l1\nl2")
	if ev := nextEvent(t, st); ev.Data != "l1\nl2" {
		t.Fatalf("data = %q", ev.Data)
	}
}

func TestStreamHeartbeat(t *testing.T) {
	c, _ := streamClient(t, fastHeartbeat)
	st := c.Stream("/broadcast?channels=announcements")
	firstFrame(t, st, preamble)
	ev, ok := st.Next(500 * time.Millisecond)
	if !ok || ev != (tests.Event{Comment: "ping"}) {
		t.Fatalf("frame after the preamble = %+v, %v; want a ping", ev, ok)
	}
}

func TestStreamPrivateChannelOwnUser(t *testing.T) {
	c, s := streamClient(t, 0)
	u := createUser(t)
	tests.LoginAs(c, u, false)
	ch := "user." + strconv.FormatInt(u.ID, 10)
	st := c.Stream("/broadcast?channels=" + ch)
	send(t, s, ch, "notice", "for you")
	if ev := nextEvent(t, st); ev.Data != "for you" {
		t.Fatalf("data = %q", ev.Data)
	}
}

func TestStreamPrivateChannelOtherUser403(t *testing.T) {
	c, _ := streamClient(t, 0)
	guest, _ := streamClient(t, 0)
	u := createUser(t)
	other := createUser(t)
	// Log in before the client's server starts: LoginAs adds a route.
	tests.LoginAs(c, u, false)
	own := "/broadcast?channels=user." + strconv.FormatInt(u.ID, 10)
	if got := guest.StreamStatus(own); got != http.StatusForbidden {
		t.Fatalf("guest: status %d, want 403", got)
	}
	if got := c.StreamStatus("/broadcast?channels=user." + strconv.FormatInt(other.ID, 10)); got != http.StatusForbidden {
		t.Fatalf("other user: status %d, want 403", got)
	}
	if got := c.StreamStatus(own); got != http.StatusOK {
		t.Fatalf("own channel after login: status %d, want 200", got)
	}
}

func TestStreamUnknownChannel403(t *testing.T) {
	c, _ := streamClient(t, 0)
	for _, q := range []string{"announcements,nope", "bad%20name", "announcements.x"} {
		if got := c.StreamStatus("/broadcast?channels=" + q); got != http.StatusForbidden {
			t.Errorf("channels=%s: status %d, want 403", q, got)
		}
	}
}

func TestStreamBadChannelsParam400(t *testing.T) {
	c, _ := streamClient(t, 0)
	names := make([]string, 21)
	for i := range names {
		names[i] = "c" + strconv.Itoa(i)
	}
	for _, path := range []string{
		"/broadcast",
		"/broadcast?channels=",
		"/broadcast?channels=%20,%20",
		"/broadcast?channels=" + strings.Join(names, ","),
	} {
		if got := c.StreamStatus(path); got != http.StatusBadRequest {
			t.Errorf("%s: status %d, want 400", path, got)
		}
	}
}

func TestStreamDuplicateChannelsCountOnce(t *testing.T) {
	c, _ := streamClient(t, 0)
	names := make([]string, 25)
	for i := range names {
		names[i] = " announcements "
	}
	if got := c.StreamStatus("/broadcast?channels=" + strings.ReplaceAll(strings.Join(names, ","), " ", "%20")); got != http.StatusOK {
		t.Fatalf("status %d, want 200", got)
	}
}

func TestAPIStreamWithToken(t *testing.T) {
	c, s := streamClient(t, 0)
	u := createUser(t)
	tok, err := auth.IssueToken(context.Background(), s.DB, u.ID, "test", nil)
	if err != nil {
		t.Fatal(err)
	}
	ch := "user." + strconv.FormatInt(u.ID, 10)
	st := bearer(c, tok).Stream("/api/broadcast?channels=" + ch)
	send(t, s, ch, "notice", "via api")
	if ev := nextEvent(t, st); ev.Data != "via api" {
		t.Fatalf("data = %q", ev.Data)
	}
}

func TestAPIStreamWithoutToken401(t *testing.T) {
	c, _ := streamClient(t, 0)
	if got := c.StreamStatus("/api/broadcast?channels=announcements"); got != http.StatusUnauthorized {
		t.Fatalf("status %d, want 401", got)
	}
}

func TestStreamClosesAfterSessionVersionBump(t *testing.T) {
	c, s := streamClient(t, fastHeartbeat)
	u := createUser(t)
	tests.LoginAs(c, u, false)
	st := c.Stream("/broadcast?channels=user." + strconv.FormatInt(u.ID, 10))
	waitPing(t, st) // a recheck passed: the stream outlives a tick
	waitPing(t, st)
	if _, err := s.DB.Exec(context.Background(),
		`UPDATE users SET session_version = session_version + 1 WHERE id = $1`, u.ID); err != nil {
		t.Fatal(err)
	}
	if !st.Closed(time.Second) {
		t.Fatal("stream still open 1s after session_version changed")
	}
}

func TestStreamClosesAfterTokenRevoke(t *testing.T) {
	c, s := streamClient(t, fastHeartbeat)
	u := createUser(t)
	ctx := context.Background()
	tok, err := auth.IssueToken(ctx, s.DB, u.ID, "test", nil)
	if err != nil {
		t.Fatal(err)
	}
	st := bearer(c, tok).Stream("/api/broadcast?channels=announcements")
	waitPing(t, st)
	waitPing(t, st)
	id, _, _ := strings.Cut(tok, "|")
	if _, err := s.DB.Exec(ctx, `DELETE FROM personal_access_tokens WHERE id = $1`, id); err != nil {
		t.Fatal(err)
	}
	if !st.Closed(time.Second) {
		t.Fatal("stream still open 1s after the token was deleted")
	}
}

func TestStreamEndsWhenHubStops(t *testing.T) {
	c, _ := streamClient(t, 0) // 20s heartbeat: only the hub can end it
	st := c.Stream("/broadcast?channels=announcements")
	c.StopHub()
	if !st.Closed(time.Second) {
		t.Fatal("stream still open 1s after the hub stopped")
	}
}

// sessionStream logs a user in on a fast-heartbeat client, opens their
// private stream and waits until two rechecks passed, so a later close is
// caused by what the test does next.
func sessionStream(t *testing.T) (*tests.Client, *services.Services, *tests.Stream) {
	t.Helper()
	c, s := streamClient(t, fastHeartbeat)
	u := createUser(t)
	tests.LoginAs(c, u, false)
	st := c.Stream("/broadcast?channels=user." + strconv.FormatInt(u.ID, 10))
	waitPing(t, st)
	waitPing(t, st)
	return c, s, st
}

func TestStreamClosesAfterLogout(t *testing.T) {
	c, _, st := sessionStream(t)
	// Another tab: same cookie jar, its own request.
	other := c.WithHeader("X-Tab", "2")
	if res := other.PostForm("/logout", nil); res.Code != http.StatusSeeOther {
		t.Fatalf("logout: status %d, want 303", res.Code)
	}
	if !st.Closed(time.Second) {
		t.Fatal("stream still open 1s after logout")
	}
}

func TestStreamClosesWhenSessionRowDeleted(t *testing.T) {
	c, s, st := sessionStream(t)
	if _, err := s.DB.Exec(context.Background(), `DELETE FROM sessions WHERE token = $1`, c.Cookie("session")); err != nil {
		t.Fatal(err)
	}
	if !st.Closed(time.Second) {
		t.Fatal("stream still open 1s after the session row was deleted")
	}
}

func TestStreamClosesWhenSessionExpires(t *testing.T) {
	c, s, st := sessionStream(t)
	if _, err := s.DB.Exec(context.Background(),
		`UPDATE sessions SET expiry = now() - interval '1 second' WHERE token = $1`, c.Cookie("session")); err != nil {
		t.Fatal(err)
	}
	if !st.Closed(time.Second) {
		t.Fatal("stream still open 1s after the session expired")
	}
}

// A recheck that stalls (here on a locked sessions table) must not hold the
// stream open: it is given one heartbeat, then the stream closes and the
// client reconnects.
func TestStreamClosesWhenRecheckStalls(t *testing.T) {
	_, s, st := sessionStream(t)
	ctx := context.Background()
	tx, err := s.DB.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tx.Rollback(ctx) }) // before the tables are truncated
	if _, err := tx.Exec(ctx, `LOCK TABLE sessions IN ACCESS EXCLUSIVE MODE`); err != nil {
		t.Fatal(err)
	}
	if !st.Closed(time.Second) {
		t.Fatal("stream still open 1s into a stalled recheck")
	}
}

// The stream reads the session, never writes it: its expiry is what the
// login left, however many heartbeats pass.
func TestStreamDoesNotTouchSession(t *testing.T) {
	c, s, st := sessionStream(t)
	token := c.Cookie("session")
	var before time.Time
	if err := s.DB.QueryRow(context.Background(), `SELECT expiry FROM sessions WHERE token = $1`, token).Scan(&before); err != nil {
		t.Fatal(err)
	}
	waitPing(t, st)
	waitPing(t, st)
	var after time.Time
	if err := s.DB.QueryRow(context.Background(), `SELECT expiry FROM sessions WHERE token = $1`, token).Scan(&after); err != nil {
		t.Fatal(err)
	}
	if !after.Equal(before) {
		t.Fatalf("session expiry moved from %v to %v while streaming", before, after)
	}
}
