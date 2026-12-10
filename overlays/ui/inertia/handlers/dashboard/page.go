package dashboard

import (
	"fmt"

	"github.com/labstack/echo/v5"
	"github.com/romsar/gonertia/v3"

	"app/internal/broadcast"
	"app/internal/web"
	"app/models"
	"app/services"
)

// Show renders the dashboard and points it (props.stream) at the user's
// private stream, starting after the newest message so nothing older is
// replayed. The URL is the Templ dashboard's.
func Show(s *services.Services) echo.HandlerFunc {
	return func(c *echo.Context) error {
		ctx := c.Request().Context()
		props := gonertia.Props{}
		if u, ok := models.CurrentUser(ctx); ok {
			last, err := broadcast.LastID(ctx, s.DB)
			if err != nil {
				return fmt.Errorf("dashboard: last broadcast id: %w", err)
			}
			props["stream"] = fmt.Sprintf("/broadcast?channels=user.%d&last_event_id=%d", u.ID, last)
		}
		return web.Page(c, s, "Dashboard", props)
	}
}
