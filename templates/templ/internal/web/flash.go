package web

import (
	"context"

	"github.com/alexedwards/scs/v2"
	"github.com/labstack/echo/v5"
)

const flashKey = "flash"

// Flash stores a message for the next full page render. It is stored as a
// []string{kind, msg}, a type gob encodes without registration.
func Flash(c *echo.Context, s *scs.SessionManager, kind, msg string) {
	s.Put(c.Request().Context(), flashKey, []string{kind, msg})
}

// PopFlash returns and removes the pending flash message, so it shows once.
func PopFlash(ctx context.Context, s *scs.SessionManager) (kind, msg string, ok bool) {
	if !s.Exists(ctx, flashKey) {
		return "", "", false
	}
	v, _ := s.Pop(ctx, flashKey).([]string)
	if len(v) != 2 {
		return "", "", false
	}
	return v[0], v[1], true
}
