package web

import (
	"errors"
	"net/http"
	"strings"

	"github.com/labstack/echo/v5"
	"github.com/labstack/echo/v5/middleware"

	"app/services"
	"app/views/layouts"
	"app/views/pages"
)

// ErrorHandler renders errors as JSON for API clients and as an HTML page
// otherwise. 5xx responses carry only the status text, never err's text.
func ErrorHandler(s *services.Services) echo.HTTPErrorHandler {
	return func(c *echo.Context, err error) {
		// RequestLogger already handled it (it calls this, then returns err).
		if r, _ := echo.UnwrapResponse(c.Response()); r != nil && r.Committed {
			return
		}

		status := http.StatusInternalServerError
		var sc echo.HTTPStatusCoder
		if errors.As(err, &sc) && sc.StatusCode() != 0 {
			status = sc.StatusCode()
		}
		msg := http.StatusText(status)
		var he *echo.HTTPError
		if status < http.StatusInternalServerError && errors.As(err, &he) && he.Message != "" {
			msg = he.Message
		}

		// Recover sits outside RequestLogger, so panics are logged only here.
		var pe *middleware.PanicStackError
		if errors.As(err, &pe) {
			s.Log.Error("panic", "method", c.Request().Method, "path", c.Request().URL.Path, "error", pe.Err, "stack", string(pe.Stack))
		}

		h := c.Response().Header()
		h.Del(echo.HeaderContentEncoding)
		h.Del(echo.HeaderContentLength)
		h.Del(echo.HeaderContentDisposition)

		var werr error
		switch {
		case c.Request().Method == http.MethodHead:
			werr = c.NoContent(status)
		case wantsJSON(c.Request()):
			werr = c.JSON(status, map[string]any{"message": msg, "status": status})
		default:
			p := layouts.Page{Title: msg, AppName: s.Config.AppName, CSRFToken: CSRFToken(c), Vite: s.Vite}
			if rerr := Render(c, status, pages.Error(p, status, msg)); rerr != nil {
				werr = c.String(status, msg)
			}
		}
		if werr != nil {
			s.Log.Error("error handler: write response", "error", werr)
		}
	}
}

func wantsJSON(r *http.Request) bool {
	p := r.URL.Path
	if p == "/api" || strings.HasPrefix(p, "/api/") {
		return true
	}
	return strings.Contains(r.Header.Get(echo.HeaderAccept), echo.MIMEApplicationJSON)
}
