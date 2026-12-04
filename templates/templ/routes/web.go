// Package routes lists every HTTP route, by hand.
package routes

import (
	"net/http"

	"github.com/labstack/echo/v5"

	"app/handlers/welcome"
	"app/public"
	"app/services"
)

// Web registers the browser-facing routes.
func Web(e *echo.Echo, s *services.Services) {
	e.GET("/", welcome.Show(s))
	e.POST("/welcome/ping", welcome.Ping(s))

	e.GET("/up", func(c *echo.Context) error { return c.String(http.StatusOK, "ok") })

	// Vite output, only under /build/. Echo refuses ".", ".." and empty
	// segments here, so the FS cannot be escaped and no route is shadowed.
	e.StaticFS("/build/", public.Build)
	e.FileFS("/favicon.ico", "favicon.ico", public.Favicon)
}
