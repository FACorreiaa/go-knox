package routes

import (
	"github.com/labstack/echo/v5"

	"app/services"
)

// pageMiddleware returns the middleware every page route runs first, before
// its own guest, auth and throttle middleware. This is the Templ UI's file:
// Templ pages need nothing extra, so it returns nil. A different UI replaces
// this file.
func pageMiddleware(*services.Services) []echo.MiddlewareFunc { return nil }
