// Package dashboard serves the signed-in landing page.
package dashboard

import (
	"fmt"
	"net/http"

	"github.com/labstack/echo/v5"

	"app/events"
	"app/internal/broadcast"
	ievents "app/internal/events"
	"app/internal/web"
	"app/models"
	"app/services"
	"app/views/pages"
)

// Show renders the dashboard and points it at the user's private stream,
// starting after the newest message so nothing older is replayed.
func Show(s *services.Services) echo.HandlerFunc {
	return func(c *echo.Context) error {
		ctx := c.Request().Context()
		p := web.NewPage(c, s, "Dashboard")
		if p.User != nil {
			last, err := broadcast.LastID(ctx, s.DB)
			if err != nil {
				return fmt.Errorf("dashboard: last broadcast id: %w", err)
			}
			p.Stream = fmt.Sprintf("/broadcast?channels=user.%d&last_event_id=%d", p.User.ID, last)
		}
		return web.Render(c, http.StatusOK, pages.Dashboard(p))
	}
}

// Notify sends the signed-in user a test notification over their stream.
func Notify(s *services.Services) echo.HandlerFunc {
	return func(c *echo.Context) error {
		ctx := c.Request().Context()
		u, ok := models.CurrentUser(ctx)
		if !ok {
			return echo.ErrUnauthorized
		}
		if err := ievents.Dispatch(ctx, s.Events, events.NotificationSent{UserID: u.ID, Message: "Test notification"}); err != nil {
			return fmt.Errorf("dashboard: notify: %w", err)
		}
		return c.NoContent(http.StatusNoContent)
	}
}
