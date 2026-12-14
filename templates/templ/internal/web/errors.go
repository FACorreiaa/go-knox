// Package web holds the HTTP glue shared by handlers: sessions and flash
// messages, rate limits, the error handler, and the UI's page responses
// (the page renderer and the error page, which each UI provides).
package web

import (
	"errors"
	"net/http"
	"strings"

	"github.com/labstack/echo/v5"
	"github.com/labstack/echo/v5/middleware"

	"app/policies"
	"app/services"
)

// ErrorHandler renders errors as JSON for API clients and as an HTML page
// otherwise (renderErrorPage, in error_page.go). 5xx responses carry only the
// status text, never err's text.
func ErrorHandler(s *services.Services) echo.HTTPErrorHandler {
	return func(c *echo.Context, err error) {
		// RequestLogger already handled it (it calls this, then returns err).
		if r, _ := echo.UnwrapResponse(c.Response()); r != nil && r.Committed {
			return
		}

		status := http.StatusInternalServerError
		var sc echo.HTTPStatusCoder
		switch {
		case errors.As(err, &sc) && sc.StatusCode() != 0:
			status = sc.StatusCode()
		case errors.Is(err, policies.ErrForbidden):
			status = http.StatusForbidden
		}
		msg := http.StatusText(status)
		var he *echo.HTTPError
		if status < http.StatusInternalServerError && errors.As(err, &he) && he.Message != "" {
			msg = he.Message
		}

		// Recover sits outside RequestLogger, so panics are logged only here.
		var pe *middleware.PanicStackError
		if errors.As(err, &pe) {
			path, _ := LogPath(c.Request().URL.Path)
			s.Log.Error("panic", "method", c.Request().Method, "path", path, "error", pe.Err, "stack", string(pe.Stack))
		}

		h := c.Response().Header()
		h.Del(echo.HeaderContentEncoding)
		h.Del(echo.HeaderContentLength)
		h.Del(echo.HeaderContentDisposition)

		var werr error
		switch {
		case c.Request().Method == http.MethodHead:
			werr = c.NoContent(status)
		case WantsJSON(c.Request()):
			werr = c.JSON(status, map[string]any{"message": msg, "status": status})
		default:
			if rerr := renderErrorPage(c, s, status, msg); rerr != nil {
				werr = c.String(status, msg)
			}
		}
		if werr != nil {
			s.Log.Error("error handler: write response", "error", werr)
		}
	}
}

// LogPath returns a request path as it may be logged, and whether it was
// redacted. A /reset-password/<token> path holds a live reset token, so it
// becomes "/reset-password/[redacted]"; log no query with it either, since
// that carries the account's email.
func LogPath(p string) (string, bool) {
	if strings.HasPrefix(p, "/reset-password/") {
		return "/reset-password/[redacted]", true
	}
	return p, false
}

// WantsJSON reports whether the request is an API call or asks for JSON.
func WantsJSON(r *http.Request) bool {
	p := r.URL.Path
	if p == "/api" || strings.HasPrefix(p, "/api/") {
		return true
	}
	return strings.Contains(r.Header.Get(echo.HeaderAccept), echo.MIMEApplicationJSON)
}
