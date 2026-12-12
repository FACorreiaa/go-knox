// Package welcome serves the landing page.
package welcome

import (
	"fmt"

	"github.com/labstack/echo/v5"

	"app/internal/web"
	"app/jobs"
	"app/services"
)

// Show renders the welcome page.
func Show(s *services.Services) echo.HandlerFunc {
	return func(c *echo.Context) error {
		return web.Page(c, s, "Welcome", nil)
	}
}

// Ping queues the example job and goes back with a flash message, which the
// page shows.
func Ping(s *services.Services) echo.HandlerFunc {
	return func(c *echo.Context) error {
		if _, err := s.Queue.Insert(c.Request().Context(), jobs.ExampleArgs{Message: "ping"}, nil); err != nil {
			return fmt.Errorf("enqueue example job: %w", err)
		}
		web.Flash(c, s.Sessions, "success", "Pinged")
		return web.Back(c, s, nil)
	}
}
