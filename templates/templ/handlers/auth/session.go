package auth

import (
	"errors"
	"net/http"
	"strings"

	"github.com/labstack/echo/v5"

	"app/internal/auth"
	"app/internal/web"
	"app/services"
	authviews "app/views/auth"
)

// ShowLogin renders the login form.
func ShowLogin(s *services.Services) echo.HandlerFunc {
	return func(c *echo.Context) error {
		return web.Render(c, http.StatusOK, authviews.Login(web.NewPage(c, s, "Log in"), "", ""))
	}
}

// Login checks the credentials and starts a session. Unknown email and wrong
// password give the same answer.
func Login(s *services.Services) echo.HandlerFunc {
	return func(c *echo.Context) error {
		ctx := c.Request().Context()
		email := strings.ToLower(strings.TrimSpace(c.FormValue("email")))
		u, err := auth.Attempt(ctx, s.DB, email, c.FormValue("password"))
		if errors.Is(err, auth.ErrInvalidCredentials) {
			return web.Render(c, http.StatusUnprocessableEntity,
				authviews.Login(web.NewPage(c, s, "Log in"), email, "These credentials do not match our records."))
		}
		if err != nil {
			return err
		}
		remember := c.FormValue("remember") == "on"
		if err := auth.Login(ctx, s.Sessions, u, remember, s.Config.SessionRememberLifetime); err != nil {
			return err
		}
		return c.Redirect(http.StatusSeeOther, auth.Intended(ctx, s.Sessions, "/dashboard"))
	}
}

// Logout ends the session.
func Logout(s *services.Services) echo.HandlerFunc {
	return func(c *echo.Context) error {
		if err := auth.Logout(c.Request().Context(), s.Sessions); err != nil {
			return err
		}
		return c.Redirect(http.StatusSeeOther, "/")
	}
}
