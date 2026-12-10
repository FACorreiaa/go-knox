package auth

// TODO(Task 6): stubs. Task 6 replaces this file with the Inertia page
// handlers (validation through web.Back, success redirects and flashes as the
// Templ handlers). Until then each handler only renders its component.

import (
	"github.com/labstack/echo/v5"

	"app/internal/web"
	"app/services"
)

func stub(s *services.Services, component string) echo.HandlerFunc {
	return func(c *echo.Context) error { return web.Page(c, s, component, nil) }
}

func ShowRegister(s *services.Services) echo.HandlerFunc       { return stub(s, "Auth/Register") }
func Register(s *services.Services) echo.HandlerFunc           { return stub(s, "Auth/Register") }
func ShowLogin(s *services.Services) echo.HandlerFunc          { return stub(s, "Auth/Login") }
func Login(s *services.Services) echo.HandlerFunc              { return stub(s, "Auth/Login") }
func ShowForgotPassword(s *services.Services) echo.HandlerFunc { return stub(s, "Auth/ForgotPassword") }
func ForgotPassword(s *services.Services) echo.HandlerFunc     { return stub(s, "Auth/ForgotPassword") }
func ShowResetPassword(s *services.Services) echo.HandlerFunc  { return stub(s, "Auth/ResetPassword") }
func ResetPassword(s *services.Services) echo.HandlerFunc      { return stub(s, "Auth/ResetPassword") }
func ShowVerifyNotice(s *services.Services) echo.HandlerFunc   { return stub(s, "Auth/VerifyEmail") }
