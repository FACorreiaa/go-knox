package feature_test

import (
	"net/http"
	"testing"

	"github.com/labstack/echo/v5"

	"app/routes"
	"app/services"
	"app/tests"
)

// TestPageMiddlewareOnlyOnPages checks that the UI's page middleware runs on
// page routes, before their own guest/auth middleware, and nowhere else.
func TestPageMiddlewareOnlyOnPages(t *testing.T) {
	routes.PageMiddlewareHook = func(*services.Services) []echo.MiddlewareFunc {
		return []echo.MiddlewareFunc{func(next echo.HandlerFunc) echo.HandlerFunc {
			return func(c *echo.Context) error {
				c.Response().Header().Set("X-Page", "1")
				return next(c)
			}
		}}
	}
	t.Cleanup(func() { routes.PageMiddlewareHook = nil })
	c := tests.New(t)

	if got := c.Get("/login").AssertOK().Header.Get("X-Page"); got != "1" {
		t.Fatalf("/login X-Page = %q, want 1", got)
	}
	// A guest is redirected by RequireAuth, which runs after the page middleware.
	if got := c.Get("/dashboard").AssertStatus(http.StatusSeeOther).Header.Get("X-Page"); got != "1" {
		t.Fatalf("/dashboard (guest redirect) X-Page = %q, want 1", got)
	}

	if got := c.Get("/up").AssertOK().Header.Get("X-Page"); got != "" {
		t.Fatalf("/up X-Page = %q, want none", got)
	}
	if got := c.Get("/broadcast").AssertStatus(http.StatusBadRequest).Header.Get("X-Page"); got != "" {
		t.Fatalf("/broadcast (400) X-Page = %q, want none", got)
	}
	if got := c.Stream("/broadcast?channels=announcements").Header.Get("X-Page"); got != "" {
		t.Fatalf("/broadcast stream X-Page = %q, want none", got)
	}
	if got := c.Get("/api/user").AssertStatus(http.StatusUnauthorized).Header.Get("X-Page"); got != "" {
		t.Fatalf("/api/user X-Page = %q, want none", got)
	}

	// POST /dashboard/notify answers 204, not a page.
	tests.LoginAs(c, createUser(t, verified), false)
	if got := c.PostForm("/dashboard/notify", nil).AssertStatus(http.StatusNoContent).Header.Get("X-Page"); got != "" {
		t.Fatalf("/dashboard/notify X-Page = %q, want none", got)
	}
}
