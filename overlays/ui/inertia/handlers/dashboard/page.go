package dashboard

// TODO(Task 6): stub. Task 6 replaces this file with the Inertia dashboard
// handler (props.stream as on the Templ page).

import (
	"github.com/labstack/echo/v5"

	"app/internal/web"
	"app/services"
)

// Show renders the dashboard.
func Show(s *services.Services) echo.HandlerFunc {
	return func(c *echo.Context) error { return web.Page(c, s, "Dashboard", nil) }
}
