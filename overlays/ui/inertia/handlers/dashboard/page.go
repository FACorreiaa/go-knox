package dashboard

import (
	"github.com/labstack/echo/v5"
	"github.com/romsar/gonertia/v3"

	"app/internal/web"
	"app/models"
	"app/services"
)

// Show renders the dashboard and points it (props.stream) at the user's
// private stream (StreamURL, shared with every UI).
func Show(s *services.Services) echo.HandlerFunc {
	return func(c *echo.Context) error {
		ctx := c.Request().Context()
		props := gonertia.Props{}
		if u, ok := models.CurrentUser(ctx); ok {
			stream, err := StreamURL(ctx, s, u.ID)
			if err != nil {
				return err
			}
			props["stream"] = stream
		}
		return web.Page(c, s, "Dashboard", props)
	}
}
