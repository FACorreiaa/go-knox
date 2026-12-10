package routes

import (
	"github.com/labstack/echo/v5"

	"app/internal/web"
	"app/services"
)

// pageMiddleware returns the middleware every page route runs first, before
// its own guest, auth and throttle middleware. This is the Inertia UI's file:
// the Inertia protocol (web.Inertia), then the props every page shares
// (web.ShareProps). Only page routes get it: gonertia pops the session's
// flash data on every request it sees.
func pageMiddleware(s *services.Services) []echo.MiddlewareFunc {
	return []echo.MiddlewareFunc{web.Inertia(s.UI.Inertia), web.ShareProps(s)}
}
