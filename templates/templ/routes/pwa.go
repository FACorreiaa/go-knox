// The --pwa overlay replaces this file with the routes that serve the
// service worker and the web app manifest. The base app has none.
package routes

import (
	"github.com/labstack/echo/v5"

	"app/services"
)

// pwaRoutes registers the PWA routes. Web calls it with the other routes
// that are not pages, so they never get page middleware.
func pwaRoutes(*echo.Echo, *services.Services) {}
