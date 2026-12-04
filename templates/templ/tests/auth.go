package tests

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/labstack/echo/v5"

	"app/internal/auth"
	"app/models"
)

const loginAsPath = "/test/login-as/"

// LoginAs logs u in on c's session, as auth.Login does after a real login,
// and returns the login response (its Set-Cookie carries the remember-me
// attributes). The first call registers a test-only POST /test/login-as/:id
// route on the client's server.
func LoginAs(c *Client, u *models.User, remember bool) *Response {
	c.t.Helper()
	c.loginAs.Do(func() {
		s := c.svc
		c.e.POST(loginAsPath+":id", func(ec *echo.Context) error {
			id, err := strconv.ParseInt(ec.Param("id"), 10, 64)
			if err != nil {
				return echo.ErrNotFound
			}
			ctx := ec.Request().Context()
			user, err := models.FindUser(ctx, s.DB, id)
			if err != nil {
				return err
			}
			remember := ec.FormValue("remember") == "on"
			if err := auth.Login(ctx, s.Sessions, user, remember, s.Config.SessionRememberLifetime); err != nil {
				return err
			}
			return ec.NoContent(http.StatusNoContent)
		})
	})
	body := ""
	if remember {
		body = "remember=on"
	}
	res := c.do(http.MethodPost, loginAsPath+strconv.FormatInt(u.ID, 10), strings.NewReader(body), http.Header{
		"Content-Type":   {"application/x-www-form-urlencoded"},
		"Sec-Fetch-Site": {"same-origin"}, // passes CSRF even on a WithoutFetchMetadata client
	})
	if res.Code != http.StatusNoContent {
		c.t.Fatalf("LoginAs(%d): status %d\n%s", u.ID, res.Code, res.Body)
	}
	return res
}
