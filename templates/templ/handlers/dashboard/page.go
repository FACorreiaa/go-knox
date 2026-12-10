package dashboard

import (
	"fmt"
	"net/http"

	"github.com/labstack/echo/v5"

	"app/internal/broadcast"
	"app/internal/web"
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
