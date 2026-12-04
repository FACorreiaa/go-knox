// Package dashboard serves the signed-in landing page.
package dashboard

import (
	"net/http"

	"github.com/labstack/echo/v5"

	"app/internal/web"
	"app/services"
	"app/views/pages"
)

// Show renders the dashboard.
func Show(s *services.Services) echo.HandlerFunc {
	return func(c *echo.Context) error {
		return web.Render(c, http.StatusOK, pages.Dashboard(web.NewPage(c, s, "Dashboard")))
	}
}
