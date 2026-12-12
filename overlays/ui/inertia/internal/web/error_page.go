package web

import (
	"github.com/labstack/echo/v5"

	"app/services"
)

// renderErrorPage writes the error page for status, with msg as its message:
// the Error component with props {status, message}, as JSON for an Inertia
// visit and as a full page otherwise. ErrorHandler calls it and falls back to
// plain text if it fails. This is the Inertia UI's file.
//
// The shared props are computed here: a request for an unmatched route, or
// one CSRF refused, never reached the page middleware that sets them.
func renderErrorPage(c *echo.Context, s *services.Services, status int, msg string) error {
	props := sharedProps(c, s)
	props["status"] = status
	props["message"] = msg
	return PageStatus(c, s, status, "Error", props)
}
