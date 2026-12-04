// Package welcome serves the landing page.
package welcome

import (
	"net/http"
	"time"

	"github.com/labstack/echo/v5"

	"app/internal/web"
	"app/services"
	"app/views/components"
	"app/views/pages"
)

// Show renders the welcome page.
func Show(s *services.Services) echo.HandlerFunc {
	return func(c *echo.Context) error {
		return web.Render(c, http.StatusOK, pages.Welcome(web.NewPage(c, s, s.Config.AppName)))
	}
}

// Ping answers the htmx button with a fragment and leaves a flash message
// for the next full page load.
func Ping(s *services.Services) echo.HandlerFunc {
	return func(c *echo.Context) error {
		web.Flash(c, s.Sessions, "success", "Pinged")
		return web.Render(c, http.StatusOK, components.Pong(time.Now()))
	}
}
