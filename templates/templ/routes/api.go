package routes

import (
	"net/http"
	"runtime"

	"github.com/labstack/echo/v5"

	"app/services"
)

// API registers the routes under /api.
func API(g *echo.Group, s *services.Services) {
	g.GET("/version", func(c *echo.Context) error {
		return c.JSON(http.StatusOK, map[string]string{"app": s.Config.AppName, "go": runtime.Version()})
	})
}
