package routes

import (
	"net/http"
	"runtime"
	"time"

	"github.com/labstack/echo/v5"

	"app/handlers/api"
	"app/handlers/broadcast"
	"app/internal/auth"
	"app/internal/web"
	"app/services"
)

// API registers the routes under /api. They use no session and no CSRF; see
// bootstrap's stateless. Protected routes take a bearer token.
func API(g *echo.Group, s *services.Services) {
	g.GET("/version", func(c *echo.Context) error {
		return c.JSON(http.StatusOK, map[string]string{"app": s.Config.AppName, "go": runtime.Version()})
	})

	// Throttle stores are created here, so each server has its own counters.
	g.POST("/tokens", api.CreateToken(s), web.Throttle(s.Now, 5, time.Minute, web.KeyIP))

	token := auth.RequireToken(s.DB)
	g.DELETE("/tokens/current", api.RevokeCurrentToken(s), token)
	g.GET("/user", api.User(), token)
	g.GET("/broadcast", broadcast.Stream(s), token)
}
