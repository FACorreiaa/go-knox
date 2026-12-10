// Inertia tests of the dashboard page.
package feature_test

import (
	"fmt"
	"net/http"
	"testing"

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
	want := fmt.Sprintf("/broadcast?channels=user.%d&last_event_id=%d", u.ID, last)
	if p["stream"] != want {
		t.Fatalf("props.stream = %v, want %q", p["stream"], want)
	}
	user, _ := p["auth"].(map[string]any)["user"].(map[string]any)
	if user["email"] != u.Email {
		t.Fatalf("props.auth.user = %v", user)
	}
}
