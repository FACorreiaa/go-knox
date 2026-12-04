// Package web holds the HTTP glue shared by handlers: rendering, flash
// messages and the error handler.
package web

import (
	"bytes"

	"github.com/a-h/templ"
	"github.com/labstack/echo/v5"
	"github.com/labstack/echo/v5/middleware"

	"app/models"
	"app/services"
	"app/views/layouts"
)

// Render writes comp as an HTML response. It renders into a buffer first, so
// a failing component yields a clean error instead of a half-written page and
// session changes made during rendering are still committed.
func Render(c *echo.Context, status int, comp templ.Component) error {
	var buf bytes.Buffer
	if err := comp.Render(c.Request().Context(), &buf); err != nil {
		return err
	}
	return c.HTMLBlob(status, buf.Bytes())
}

// CSRFToken returns the token the CSRF middleware stored for this request.
func CSRFToken(c *echo.Context) string {
	t, _ := c.Get(csrfContextKey).(string)
	return t
}

// csrfContextKey is where Echo's CSRF middleware stores the token (bootstrap
// leaves CSRFConfig.ContextKey at its default).
var csrfContextKey = middleware.DefaultCSRFConfig.ContextKey

// NewPage builds the layout data for a full page and consumes the pending
// flash message, if any. Call it before writing the response.
func NewPage(c *echo.Context, s *services.Services, title string) layouts.Page {
	p := layouts.Page{
		Title:     title,
		AppName:   s.Config.AppName,
		CSRFToken: CSRFToken(c),
		Vite:      s.Vite,
	}
	p.User, _ = models.CurrentUser(c.Request().Context())
	if kind, msg, ok := PopFlash(c.Request().Context(), s.Sessions); ok {
		p.FlashKind, p.FlashMsg = kind, msg
	}
	return p
}
