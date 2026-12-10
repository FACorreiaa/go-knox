// Package welcome serves the landing page.
package welcome

// TODO(Task 6): stubs. Task 6 replaces this file with the Inertia handlers
// (Ping queues the example job, flashes and goes back).

import (
	"github.com/labstack/echo/v5"

	"app/internal/web"
	"app/services"
)

// Show renders the welcome page.
func Show(s *services.Services) echo.HandlerFunc {
	return func(c *echo.Context) error { return web.Page(c, s, "Welcome", nil) }
}

// Ping renders the welcome page.
func Ping(s *services.Services) echo.HandlerFunc {
	return func(c *echo.Context) error { return web.Page(c, s, "Welcome", nil) }
}
