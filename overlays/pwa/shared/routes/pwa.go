// This file replaces the base routes/pwa.go when the app is generated with
// --pwa. It serves the web app manifest, the service worker and the files
// under /pwa/ (offline page, icons).
package routes

import (
	"io/fs"

	"github.com/labstack/echo/v5"

	"app/handlers/pwa"
	"app/public"
	"app/services"
)

// pwaRoutes registers the PWA routes. Web calls it with the other routes
// that are not pages, so they never get page middleware.
func pwaRoutes(e *echo.Echo, s *services.Services) {
	assets, err := fs.Sub(public.PWA, "pwa")
	if err != nil {
		panic(err) // the directory is embedded, so this cannot fail
	}
	e.GET("/manifest.webmanifest", pwa.Manifest(s.Config.AppName))
	e.GET("/sw.js", pwa.ServiceWorker(public.Build, assets))
	e.StaticFS("/pwa/", assets)
}
