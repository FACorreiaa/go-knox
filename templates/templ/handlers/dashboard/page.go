package dashboard

import (
	"net/http"

	"github.com/labstack/echo/v5"

	"app/internal/web"
	"app/services"
	"app/views/pages"
)

// Show renders the dashboard and points it at the user's private stream
// (StreamURL).
func Show(s *services.Services) echo.HandlerFunc {
	return func(c *echo.Context) error {
		p := web.NewPage(c, s, "Dashboard")
		if p.User != nil {
			stream, err := StreamURL(c.Request().Context(), s, p.User.ID)
			if err != nil {
				return err
			}
			p.Stream = stream
		}
		return web.Render(c, http.StatusOK, pages.Dashboard(p))
	}
}
