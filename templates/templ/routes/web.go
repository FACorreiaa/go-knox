// Package routes lists every HTTP route, by hand.
package routes

import (
	"net/http"
	"slices"
	"time"

	"github.com/labstack/echo/v5"

	authhandlers "app/handlers/auth"
	"app/handlers/broadcast"
	"app/handlers/dashboard"
	"app/handlers/welcome"
	"app/internal/auth"
	"app/internal/web"
	"app/public"
	"app/services"
)

// PageMiddlewareHook is a test hook. When non-nil, Web calls it instead of
// pageMiddleware (pages.go), so a test can see which routes get the page
// middleware. Leave it nil outside tests.
var PageMiddlewareHook func(*services.Services) []echo.MiddlewareFunc

// Web registers the browser-facing routes.
func Web(e *echo.Echo, s *services.Services) {
	// Page routes run the UI's page middleware first, then their own.
	pageMW := pageMiddleware
	if PageMiddlewareHook != nil {
		pageMW = PageMiddlewareHook
	}
	pm := pageMW(s)
	page := func(m ...echo.MiddlewareFunc) []echo.MiddlewareFunc { return slices.Concat(pm, m) }

	e.GET("/", welcome.Show(s), page()...)
	e.POST("/welcome/ping", welcome.Ping(s), page()...)

	// Throttle stores are created here, so each server has its own counters.
	// Middleware is attached per route, not through an empty-prefix group:
	// Echo would run a group's middleware on unmatched paths too, turning
	// 404s into redirects.
	guest := auth.RequireGuest()
	e.GET("/register", authhandlers.ShowRegister(s), page(guest)...)
	e.POST("/register", authhandlers.Register(s), page(guest, web.Throttle(s.Now, 10, time.Hour, web.KeyIP))...)
	e.GET("/login", authhandlers.ShowLogin(s), page(guest)...)
	// Login and forgot-password: a tight limit per IP and email, plus a
	// looser one per IP so one address cannot try many emails.
	e.POST("/login", authhandlers.Login(s), page(guest,
		web.Throttle(s.Now, 30, time.Minute, web.KeyIP), web.Throttle(s.Now, 5, time.Minute, web.KeyIPEmail))...)
	e.GET("/forgot-password", authhandlers.ShowForgotPassword(s), page(guest)...)
	e.POST("/forgot-password", authhandlers.ForgotPassword(s), page(guest,
		web.Throttle(s.Now, 30, time.Minute, web.KeyIP), web.Throttle(s.Now, 3, time.Minute, web.KeyIPEmail))...)
	e.GET("/reset-password/:token", authhandlers.ShowResetPassword(s), page(guest)...)
	e.POST("/reset-password", authhandlers.ResetPassword(s), page(guest)...)

	authed := auth.RequireAuth(s.Sessions)
	e.POST("/logout", authhandlers.Logout(s), page(authed)...)
	verified := auth.RequireVerified()
	e.GET("/dashboard", dashboard.Show(s), page(authed, verified)...)

	e.GET("/verify-email", authhandlers.ShowVerifyNotice(s), page(authed)...)
	e.POST("/email/verification-notification", authhandlers.ResendVerification(s), page(authed,
		web.Throttle(s.Now, 6, time.Minute, authhandlers.KeyUserID))...)
	e.GET("/verify-email/:id/:hash", authhandlers.Verify(s), page(authed)...)

	// The routes below are not pages, so they never get page middleware.

	// The dashboard's test notification answers 204, not a page. Page
	// middleware may consume state meant for the next page (Inertia pops the
	// pending flash), so it must not run here.
	e.POST("/dashboard/notify", dashboard.Notify(s), authed, verified,
		web.Throttle(s.Now, 10, time.Minute, authhandlers.KeyUserID))

	// Server-sent events; guests may subscribe to public channels.
	e.GET("/broadcast", broadcast.Stream(s))

	e.GET("/up", func(c *echo.Context) error { return c.String(http.StatusOK, "ok") })

	pwaRoutes(e, s)

	// Vite output, only under /build/. Echo refuses ".", ".." and empty
	// segments here, so the FS cannot be escaped and no route is shadowed.
	e.StaticFS("/build/", public.Build)
	e.FileFS("/favicon.ico", "favicon.ico", public.Favicon)
}
