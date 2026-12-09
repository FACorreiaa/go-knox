package routes

import (
	"context"
	"strconv"

	"app/internal/broadcast"
	"app/models"
)

// Channels registers the broadcast channels and who may subscribe to them.
// Every channel the app serves is listed here.
func Channels(c *broadcast.Channels) {
	c.Public("announcements")
	c.Private("user.{id}", func(_ context.Context, u *models.User, p broadcast.Params) bool {
		return strconv.FormatInt(u.ID, 10) == p["id"]
	})
}
