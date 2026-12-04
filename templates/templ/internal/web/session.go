package web

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"github.com/alexedwards/scs/v2"
	"github.com/labstack/echo/v5"
)

// Sessions loads the session for each request and commits it once, just
// before the response headers are written. It replaces scs LoadAndSave, whose
// wrapped writer outlives the middleware: the error handler writes through it
// after the handler returns and commits the session a second time.
//
// A Load error, or a Commit error after a handler that wrote nothing, is
// returned, so ErrorHandler renders it. A Commit error while the handler's
// response is being written makes that response a 500 with no Location. A
// panic leaves the session uncommitted.
func Sessions(sm *scs.SessionManager) echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c *echo.Context) error {
			res, err := echo.UnwrapResponse(c.Response())
			if err != nil {
				return err
			}
			res.Header().Add("Vary", "Cookie")

			var token string
			if ck, cerr := c.Cookie(sm.Cookie.Name); cerr == nil {
				token = ck.Value
			}
			ctx, err := sm.Load(c.Request().Context(), token)
			if err != nil {
				return fmt.Errorf("session load: %w", err)
			}
			c.SetRequest(c.Request().WithContext(ctx))

			done := false // set before committing, so a failed commit is not retried
			commit := func() error {
				done = true
				return commitAndWriteCookie(sm, ctx, res)
			}
			res.Before(func() {
				if done {
					return
				}
				// Headers are being written, so the error can't reach
				// ErrorHandler. Turn the response into a 500 instead (WriteHeader
				// sends res.Status after this hook), so a redirect or page never
				// claims success without its session. The body stays the handler's.
				if cerr := commit(); cerr != nil {
					c.Logger().Error("session commit", "error", cerr)
					res.Status = http.StatusInternalServerError
					res.Header().Del(echo.HeaderLocation)
				}
			})

			defer func() {
				if p := recover(); p != nil {
					done = true
					panic(p)
				}
			}()

			if err = next(c); err != nil || done || res.Committed {
				return err
			}
			return commit()
		}
	}
}

// commitAndWriteCookie mirrors scs commitAndWriteSessionCookie, returning the
// Commit error instead of handing it to ErrorFunc.
func commitAndWriteCookie(sm *scs.SessionManager, ctx context.Context, w http.ResponseWriter) error {
	switch sm.Status(ctx) {
	case scs.Modified:
		token, expiry, err := sm.Commit(ctx)
		if err != nil {
			return fmt.Errorf("session commit: %w", err)
		}
		sm.WriteSessionCookie(ctx, w, token, expiry)
	case scs.Destroyed:
		sm.WriteSessionCookie(ctx, w, "", time.Time{})
	}
	return nil
}
