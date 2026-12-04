package auth

import (
	"errors"
	"net/http"

	"github.com/alexedwards/scs/v2"
	"github.com/labstack/echo/v5"

	"app/internal/web"
	"app/models"
)

// LoadUser puts the session's user in the request context (models.CurrentUser).
// A session whose user is gone, or whose session_version is stale (the
// password was reset), loses its login and the request continues as a guest.
// It must run after web.Sessions.
func LoadUser(sm *scs.SessionManager, db models.DB) echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c *echo.Context) error {
			ctx := c.Request().Context()
			if !sm.Exists(ctx, userIDKey) {
				return next(c)
			}
			id, _ := sm.Get(ctx, userIDKey).(int64)
			version, hasVersion := sm.Get(ctx, sessionVersionKey).(int)
			u, err := models.FindUser(ctx, db, id)
			if err != nil && !errors.Is(err, models.ErrNotFound) {
				return err
			}
			if err != nil || !hasVersion || version != u.SessionVersion {
				sm.Remove(ctx, userIDKey)
				sm.Remove(ctx, sessionVersionKey)
				return next(c)
			}
			c.SetRequest(c.Request().WithContext(models.WithUser(ctx, u)))
			return next(c)
		}
	}
}

// RequireAuth lets only logged-in users through. A guest gets a 401 when
// asking for JSON, and otherwise a redirect to /login that remembers the URL
// (see Intended).
func RequireAuth(sm *scs.SessionManager) echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c *echo.Context) error {
			if _, ok := models.CurrentUser(c.Request().Context()); ok {
				return next(c)
			}
			if web.WantsJSON(c.Request()) {
				return echo.NewHTTPError(http.StatusUnauthorized, "Unauthenticated.")
			}
			SetIntended(c.Request().Context(), sm, c.Request())
			return c.Redirect(http.StatusSeeOther, "/login")
		}
	}
}

// RequireGuest sends logged-in users to /dashboard, e.g. from the login page.
func RequireGuest() echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c *echo.Context) error {
			if _, ok := models.CurrentUser(c.Request().Context()); ok {
				return c.Redirect(http.StatusSeeOther, "/dashboard")
			}
			return next(c)
		}
	}
}

// RequireVerified lets through only users whose email is verified. Put it
// after RequireAuth; on its own it answers a guest with a 401.
func RequireVerified() echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c *echo.Context) error {
			u, ok := models.CurrentUser(c.Request().Context())
			switch {
			case !ok:
				return echo.NewHTTPError(http.StatusUnauthorized, "Unauthenticated.")
			case u.EmailVerifiedAt != nil:
				return next(c)
			case web.WantsJSON(c.Request()):
				return echo.NewHTTPError(http.StatusForbidden, "Your email address is not verified.")
			default:
				return c.Redirect(http.StatusSeeOther, "/verify-email")
			}
		}
	}
}
