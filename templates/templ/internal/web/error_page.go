package web

import (
	"github.com/labstack/echo/v5"

	"app/models"
	"app/services"
	"app/views/layouts"
	"app/views/pages"
)

// renderErrorPage writes the HTML error page for status, with msg as its
// message. ErrorHandler calls it and falls back to plain text if it fails.
// This is the Templ UI's file; a different UI replaces it.
func renderErrorPage(c *echo.Context, s *services.Services, status int, msg string) error {
	u, _ := models.CurrentUser(c.Request().Context())
	p := layouts.Page{Title: msg, AppName: s.Config.AppName, CSRFToken: CSRFToken(c), Vite: s.Vite, User: u}
	return Render(c, status, pages.Error(p, status, msg))
}
