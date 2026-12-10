// Package dashboard serves the signed-in landing page. notify.go and
// stream.go hold what every UI shares; page.go holds the handler that
// renders the page.
package dashboard

import (
	"fmt"
	"net/http"

	"github.com/labstack/echo/v5"

	"app/events"
	ievents "app/internal/events"
	"app/models"
	"app/services"
)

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
