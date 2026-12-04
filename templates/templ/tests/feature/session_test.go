package feature_test

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/labstack/echo/v5"

	"app/internal/web"
	"app/services"
	"app/tests"
)

// A handler error is rendered by the error handler after the session
// middleware returns; the session must still be committed exactly once.
func TestErrorResponseSetsSessionCookieOnce(t *testing.T) {
	var s *services.Services
	c := tests.New(t, tests.WithServices(func(sv *services.Services) { s = sv }))
	c.Echo().GET("/test/flash-then-404", func(c *echo.Context) error {
		web.Flash(c, s.Sessions, "success", "Saved")
		return echo.ErrNotFound
	})

	res := c.Get("/test/flash-then-404").AssertStatus(http.StatusNotFound)
	if n := len(res.Cookies("session")); n != 1 {
		t.Fatalf("session Set-Cookie headers = %d, want 1: %q", n, res.Header.Values("Set-Cookie"))
	}
	vary := 0
	for _, v := range res.Header.Values("Vary") {
		if v == "Cookie" {
			vary++
		}
	}
	if vary != 1 {
		t.Fatalf("Vary: Cookie headers = %d, want 1: %q", vary, res.Header.Values("Vary"))
	}
}

func TestPanicDoesNotCommitSession(t *testing.T) {
	pool := tests.DB(t)
	var s *services.Services
	c := tests.New(t, tests.WithServices(func(sv *services.Services) { s = sv }))
	c.Echo().GET("/test/put-then-panic", func(c *echo.Context) error {
		s.Sessions.Put(c.Request().Context(), "k", "v")
		panic("half-written session")
	})

	res := c.Get("/test/put-then-panic").AssertStatus(http.StatusInternalServerError)
	if cks := res.Cookies("session"); len(cks) != 0 {
		t.Fatalf("session Set-Cookie on panic: %q", res.Header.Values("Set-Cookie"))
	}
	var n int
	if err := pool.QueryRow(context.Background(), `SELECT count(*) FROM sessions`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatalf("sessions rows = %d, want 0", n)
	}
}

func TestAnonymousGetSetsNoCookie(t *testing.T) {
	c := tests.New(t)
	res := c.Get("/").AssertOK()
	if cks := res.Cookies("session"); len(cks) != 0 {
		t.Fatalf("anonymous GET set a session cookie: %q", res.Header.Values("Set-Cookie"))
	}
}

// failingStore is a session store whose every call fails.
type failingStore struct{}

func (failingStore) Find(string) ([]byte, bool, error)      { return nil, false, errors.New("store down") }
func (failingStore) Commit(string, []byte, time.Time) error { return errors.New("store down") }
func (failingStore) Delete(string) error                    { return errors.New("store down") }

func TestSessionLoadErrorRendersThroughErrorHandler(t *testing.T) {
	c := tests.New(t, tests.WithServices(func(s *services.Services) { s.Sessions.Store = failingStore{} }))
	c.Echo().GET("/test/anything", func(c *echo.Context) error { return c.String(http.StatusOK, "ok") })

	// Load only asks the store when the request carries a session token.
	c.WithHeader("Cookie", "session=some-token").
		GetJSON("/test/anything").
		AssertStatus(http.StatusInternalServerError).
		AssertJSON(map[string]any{"status": 500, "message": "Internal Server Error"}).
		AssertDontSee("store down")
}

// A handler that writes nothing leaves the commit to the middleware, which can
// still return the error for ErrorHandler to render.
func TestSessionCommitErrorRendersThroughErrorHandler(t *testing.T) {
	var s *services.Services
	c := tests.New(t, tests.WithServices(func(sv *services.Services) {
		s = sv
		s.Sessions.Store = failingStore{}
	}))
	c.Echo().GET("/test/put-write-nothing", func(c *echo.Context) error {
		s.Sessions.Put(c.Request().Context(), "k", "v")
		return nil
	})

	res := c.GetJSON("/test/put-write-nothing").
		AssertStatus(http.StatusInternalServerError).
		AssertJSON(map[string]any{"status": 500, "message": "Internal Server Error"})
	if cks := res.Cookies("session"); len(cks) != 0 {
		t.Fatalf("session Set-Cookie after failed commit: %q", res.Header.Values("Set-Cookie"))
	}
}

// A commit that fails while the handler's response is being written turns it
// into a 500: no session cookie, and no redirect to a page that needs the session.
func TestSessionCommitErrorAfterWriteIsServerError(t *testing.T) {
	var s *services.Services
	c := tests.New(t, tests.WithServices(func(sv *services.Services) {
		s = sv
		s.Sessions.Store = failingStore{}
	}))
	c.Echo().GET("/test/put-then-redirect", func(c *echo.Context) error {
		s.Sessions.Put(c.Request().Context(), "k", "v")
		return c.Redirect(http.StatusSeeOther, "/dashboard")
	})
	c.Echo().GET("/test/put-then-string", func(c *echo.Context) error {
		s.Sessions.Put(c.Request().Context(), "k", "v")
		return c.String(http.StatusOK, "ok")
	})

	for _, path := range []string{"/test/put-then-redirect", "/test/put-then-string"} {
		res := c.Get(path).AssertStatus(http.StatusInternalServerError)
		if cks := res.Cookies("session"); len(cks) != 0 {
			t.Fatalf("%s: session Set-Cookie after failed commit: %q", path, res.Header.Values("Set-Cookie"))
		}
		if loc := res.Header.Get("Location"); loc != "" {
			t.Fatalf("%s: Location = %q after failed commit", path, loc)
		}
	}
}
