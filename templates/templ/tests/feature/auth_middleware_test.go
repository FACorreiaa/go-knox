package feature_test

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/labstack/echo/v5"

	"app/database/factories"
	"app/internal/auth"
	"app/models"
	"app/services"
	"app/tests"
)

// authClient returns a client with test routes behind the auth middleware:
//
//	GET  /test/private   RequireAuth, answers the user's name
//	GET  /test/verified  RequireAuth + RequireVerified
//	GET  /test/guest     RequireGuest
//	GET  /test/intended  answers auth.Intended(..., "/x")
//	POST /test/logout    auth.Logout
//	GET  /test/deadline  pulls the session deadline in to now+30m (an idle user)
func authClient(t *testing.T) *tests.Client {
	t.Helper()
	var s *services.Services
	c := tests.New(t, tests.WithServices(func(sv *services.Services) { s = sv }))
	e := c.Echo()
	name := func(c *echo.Context) error {
		u, _ := models.CurrentUser(c.Request().Context())
		return c.String(http.StatusOK, "hello "+u.Name)
	}
	e.GET("/test/private", name, auth.RequireAuth(s.Sessions))
	e.GET("/test/verified", name, auth.RequireAuth(s.Sessions), auth.RequireVerified())
	e.GET("/test/guest", func(c *echo.Context) error { return c.String(http.StatusOK, "guest") }, auth.RequireGuest())
	e.GET("/test/intended", func(c *echo.Context) error {
		return c.String(http.StatusOK, auth.Intended(c.Request().Context(), s.Sessions, "/x"))
	})
	e.POST("/test/logout", func(c *echo.Context) error {
		if err := auth.Logout(c.Request().Context(), s.Sessions); err != nil {
			return err
		}
		return c.NoContent(http.StatusNoContent)
	})
	e.GET("/test/deadline", func(c *echo.Context) error {
		s.Sessions.SetDeadline(c.Request().Context(), time.Now().Add(30*time.Minute))
		return c.NoContent(http.StatusNoContent)
	})
	return c
}

func createUser(t *testing.T, overrides ...func(*models.User)) *models.User {
	t.Helper()
	u, err := factories.CreateUser(context.Background(), tests.DB(t), overrides...)
	if err != nil {
		t.Fatal(err)
	}
	return u
}

func verified(u *models.User) {
	now := time.Now()
	u.EmailVerifiedAt = &now
}

func assertRedirect(t *testing.T, r *tests.Response, to string) {
	t.Helper()
	r.AssertStatus(http.StatusSeeOther)
	if loc := r.Header.Get("Location"); loc != to {
		t.Fatalf("Location = %q, want %q", loc, to)
	}
}

func TestRequireAuthRedirectsGuestAndRemembersQuery(t *testing.T) {
	c := authClient(t)
	u := createUser(t)

	assertRedirect(t, c.Get("/test/private?a=1"), "/login")
	tests.LoginAs(c, u, false)
	c.Get("/test/intended").AssertOK().AssertSee("/test/private?a=1")
	c.Get("/test/private").AssertOK().AssertSee("hello " + u.Name)
}

func TestRequireAuthJSONGives401(t *testing.T) {
	c := authClient(t)
	c.GetJSON("/test/private").
		AssertStatus(http.StatusUnauthorized).
		AssertJSON(map[string]any{"status": 401, "message": "Unauthenticated."})
}

func TestRequireGuestRedirectsUser(t *testing.T) {
	c := authClient(t)
	c.Get("/test/guest").AssertOK()
	tests.LoginAs(c, createUser(t), false)
	assertRedirect(t, c.Get("/test/guest"), "/dashboard")
}

func TestRequireVerifiedRedirectsUnverified(t *testing.T) {
	c := authClient(t)
	tests.LoginAs(c, createUser(t), false)
	assertRedirect(t, c.Get("/test/verified"), "/verify-email")
	c.GetJSON("/test/verified").AssertStatus(http.StatusForbidden)

	v := authClient(t)
	u := createUser(t, verified)
	tests.LoginAs(v, u, false)
	v.Get("/test/verified").AssertOK().AssertSee("hello " + u.Name)
}

func TestSessionVersionMismatchLogsOut(t *testing.T) {
	c := authClient(t)
	u := createUser(t)
	tests.LoginAs(c, u, false)
	c.Get("/test/private").AssertOK()

	if _, err := tests.DB(t).Exec(context.Background(),
		`UPDATE users SET session_version = session_version + 1 WHERE id = $1`, u.ID); err != nil {
		t.Fatal(err)
	}
	assertRedirect(t, c.Get("/test/private"), "/login")
}

func sessionExpiry(t *testing.T, token string) time.Time {
	t.Helper()
	var expiry time.Time
	if err := tests.DB(t).QueryRow(context.Background(),
		`SELECT expiry FROM sessions WHERE token = $1`, token).Scan(&expiry); err != nil {
		t.Fatalf("session row for the cookie: %v", err)
	}
	return expiry
}

func TestLoginRememberMeExtendsServerDeadline(t *testing.T) {
	const month = 29 * 24 * time.Hour

	c := authClient(t)
	res := tests.LoginAs(c, createUser(t), true)
	cks := res.Cookies("session")
	if len(cks) != 1 {
		t.Fatalf("session cookies = %q", res.Header.Values("Set-Cookie"))
	}
	if cks[0].MaxAge < int(month.Seconds()) {
		t.Fatalf("remember: cookie Max-Age = %d, want > 29 days", cks[0].MaxAge)
	}
	if exp := sessionExpiry(t, c.Cookie("session")); !exp.After(time.Now().Add(month)) {
		t.Fatalf("remember: session expiry %v, want > now+29 days", exp)
	}

	n := authClient(t)
	res = tests.LoginAs(n, createUser(t), false)
	cks = res.Cookies("session")
	if len(cks) != 1 {
		t.Fatalf("session cookies = %q", res.Header.Values("Set-Cookie"))
	}
	if cks[0].MaxAge != 0 || !cks[0].Expires.IsZero() {
		t.Fatalf("no remember: cookie Max-Age %d, Expires %v; want a session cookie", cks[0].MaxAge, cks[0].Expires)
	}
	limit := time.Now().Add(tests.Config().SessionLifetime + time.Minute)
	if exp := sessionExpiry(t, n.Cookie("session")); exp.After(limit) {
		t.Fatalf("no remember: session expiry %v, want <= %v", exp, limit)
	}
}

func assertNear(t *testing.T, what string, got, want time.Time) {
	t.Helper()
	if d := got.Sub(want); d < -time.Minute || d > time.Minute {
		t.Fatalf("%s = %v, want about %v", what, got, want)
	}
}

func TestSessionLifetimeSlidesForActiveUser(t *testing.T) {
	lifetime := tests.Config().SessionLifetime
	c := authClient(t)
	tests.LoginAs(c, createUser(t), false)
	token := c.Cookie("session")
	atLogin := sessionExpiry(t, token)

	// More than half the lifetime left: the session is not rewritten.
	c.Get("/test/private").AssertOK()
	if got := sessionExpiry(t, token); !got.Equal(atLogin) {
		t.Fatalf("expiry moved from %v to %v with most of the lifetime left", atLogin, got)
	}

	c.Get("/test/deadline").AssertStatus(http.StatusNoContent)
	assertNear(t, "expiry after idling", sessionExpiry(t, token), time.Now().Add(30*time.Minute))

	// Less than half left: an authenticated request extends it to now+Lifetime.
	c.Get("/test/private").AssertOK()
	assertNear(t, "expiry after a request", sessionExpiry(t, token), time.Now().Add(lifetime))
	c.Get("/test/private").AssertOK().AssertSee("hello")
}

func TestSessionLifetimeDoesNotSlideForGuestOrRememberedSession(t *testing.T) {
	r := authClient(t)
	tests.LoginAs(r, createUser(t), true)
	token := r.Cookie("session")
	r.Get("/test/deadline").AssertStatus(http.StatusNoContent)
	r.Get("/test/private").AssertOK()
	// A remembered session keeps its own absolute deadline.
	assertNear(t, "remembered expiry", sessionExpiry(t, token), time.Now().Add(30*time.Minute))

	g := authClient(t)
	g.Get("/test/private?a=1") // a guest session (remembers the URL)
	token = g.Cookie("session")
	g.Get("/test/deadline").AssertStatus(http.StatusNoContent)
	g.Get("/test/intended").AssertOK()
	assertNear(t, "guest expiry", sessionExpiry(t, token), time.Now().Add(30*time.Minute))
}

func TestLogoutExpiresCookieAndDeletesSession(t *testing.T) {
	c := authClient(t)
	tests.LoginAs(c, createUser(t), true)
	token := c.Cookie("session")

	res := c.PostForm("/test/logout", nil).AssertStatus(http.StatusNoContent)
	cks := res.Cookies("session")
	if len(cks) != 1 || cks[0].MaxAge >= 0 {
		t.Fatalf("logout cookie = %q, want an expired session cookie", res.Header.Values("Set-Cookie"))
	}
	var n int
	if err := tests.DB(t).QueryRow(context.Background(),
		`SELECT count(*) FROM sessions WHERE token = $1`, token).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatal("session row still exists after logout")
	}
	assertRedirect(t, c.Get("/test/private"), "/login")
}

func TestLayoutNavShowsGuestLinksOrUser(t *testing.T) {
	c := authClient(t)
	c.Get("/").AssertOK().
		AssertSee(`href="/login"`).
		AssertSee(`href="/register"`).
		AssertDontSee(`action="/logout"`)

	u := createUser(t)
	tests.LoginAs(c, u, false)
	c.Get("/").AssertOK().
		AssertSee(u.Name).
		AssertSee(`action="/logout"`).
		AssertSee(`name="_csrf"`).
		AssertDontSee(`href="/register"`)
}
