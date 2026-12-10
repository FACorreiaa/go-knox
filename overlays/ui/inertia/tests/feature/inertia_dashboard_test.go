// Inertia tests of the dashboard page.
package feature_test

import (
	"context"
	"net/http"
	"testing"

	"app/handlers/dashboard"
	"app/tests"
)

func TestInertiaDashboardRedirectsGuest(t *testing.T) {
	c, _ := inertiaClient(t)
	assertRedirect(t, c.Inertia(http.MethodGet, "/dashboard", nil), "/login")
	c.Inertia(http.MethodGet, "/login", nil).AssertOK().AssertInertia("Auth/Login")
}

func TestInertiaDashboardProps(t *testing.T) {
	c, s := inertiaClient(t)
	u := createUser(t, verified)
	tests.LoginAs(c, u, false)
	send(t, s, "announcements", "notice", "one")
	last := send(t, s, "announcements", "notice", "two")

	p := c.Inertia(http.MethodGet, "/dashboard", nil).AssertOK().AssertInertia("Dashboard")
	// props.stream is the URL every UI's dashboard uses (dashboard.StreamURL;
	// the Templ page test pins its format), starting after the newest message.
	want, err := dashboard.StreamURL(context.Background(), s, u.ID)
	if err != nil {
		t.Fatal(err)
	}
	if p["stream"] != want {
		t.Fatalf("props.stream = %v, want %q", p["stream"], want)
	}
	prefix := "/broadcast?channels=user." + itoa(u.ID) + "&last_event_id="
	if want != prefix+itoa(last) {
		t.Fatalf("stream %q, want %s%d", want, prefix, last)
	}
	user, _ := p["auth"].(map[string]any)["user"].(map[string]any)
	if user["email"] != u.Email {
		t.Fatalf("props.auth.user = %v", user)
	}
}
