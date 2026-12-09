// Package routes lists every HTTP route, by hand.
package routes

import (
	"net/http"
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

// Web registers the browser-facing routes.
func Web(e *echo.Echo, s *services.Services) {
	e.GET("/", welcome.Show(s))
	e.POST("/welcome/ping", welcome.Ping(s))

	// Throttle stores are created here, so each server has its own counters.
	// Middleware is attached per route, not through an empty-prefix group:
	// Echo would run a group's middleware on unmatched paths too, turning
	// 404s into redirects.
	guest := auth.RequireGuest()
	e.GET("/register", authhandlers.ShowRegister(s), guest)
	e.POST("/register", authhandlers.Register(s), guest, web.Throttle(10, time.Hour, web.KeyIP))
	e.GET("/login", authhandlers.ShowLogin(s), guest)
	// Login and forgot-password: a tight limit per IP and email, plus a
	// looser one per IP so one address cannot try many emails.
	e.POST("/login", authhandlers.Login(s), guest,
		web.Throttle(30, time.Minute, web.KeyIP), web.Throttle(5, time.Minute, web.KeyIPEmail))
	e.GET("/forgot-password", authhandlers.ShowForgotPassword(s), guest)
	e.POST("/forgot-password", authhandlers.ForgotPassword(s), guest,
		web.Throttle(30, time.Minute, web.KeyIP), web.Throttle(3, time.Minute, web.KeyIPEmail))
	e.GET("/reset-password/:token", authhandlers.ShowResetPassword(s), guest)
	e.POST("/reset-password", authhandlers.ResetPassword(s), guest)

	authed := auth.RequireAuth(s.Sessions)
	e.POST("/logout", authhandlers.Logout(s), authed)
	verified := auth.RequireVerified()
	e.GET("/dashboard", dashboard.Show(s), authed, verified)
	e.POST("/dashboard/notify", dashboard.Notify(s), authed, verified,
		web.Throttle(10, time.Minute, authhandlers.KeyUserID))

	e.GET("/verify-email", authhandlers.ShowVerifyNotice(s), authed)
	e.POST("/email/verification-notification", authhandlers.ResendVerification(s), authed,
		web.Throttle(6, time.Minute, authhandlers.KeyUserID))
	e.GET("/verify-email/:id/:hash", authhandlers.Verify(s), authed)

	// Server-sent events; guests may subscribe to public channels.
	e.GET("/broadcast", broadcast.Stream(s))

	e.GET("/up", func(c *echo.Context) error { return c.String(http.StatusOK, "ok") })

	// Vite output, only under /build/. Echo refuses ".", ".." and empty
	// segments here, so the FS cannot be escaped and no route is shadowed.
	e.StaticFS("/build/", public.Build)
	e.FileFS("/favicon.ico", "favicon.ico", public.Favicon)
}
