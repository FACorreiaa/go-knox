package auth

import (
	"net/http"
	"strconv"
	"time"

	"github.com/labstack/echo/v5"

	"app/internal/signed"
	"app/internal/web"
	"app/jobs"
	"app/models"
	"app/services"
	authviews "app/views/auth"
)

// ShowVerifyNotice renders the "check your email" page with a resend form.
func ShowVerifyNotice(s *services.Services) echo.HandlerFunc {
	return func(c *echo.Context) error {
		u, _ := models.CurrentUser(c.Request().Context())
		if u.EmailVerifiedAt != nil {
			return c.Redirect(http.StatusSeeOther, "/dashboard")
		}
		return web.Render(c, http.StatusOK, authviews.VerifyEmail(web.NewPage(c, s, "Verify email")))
	}
}

// ResendVerification queues a new verification email.
func ResendVerification(s *services.Services) echo.HandlerFunc {
	return func(c *echo.Context) error {
		ctx := c.Request().Context()
		u, _ := models.CurrentUser(ctx)
		if u.EmailVerifiedAt != nil {
			return c.Redirect(http.StatusSeeOther, "/dashboard")
		}
		if _, err := s.Queue.Insert(ctx, jobs.SendVerificationEmailArgs{UserID: u.ID}, nil); err != nil {
			return err
		}
		web.Flash(c, s.Sessions, "status", "A new verification link has been sent.")
		return c.Redirect(http.StatusSeeOther, "/verify-email")
	}
}

// KeyUserID keys a throttle on the logged-in user's id.
func KeyUserID(c *echo.Context) string {
	if u, ok := models.CurrentUser(c.Request().Context()); ok {
		return "user:" + strconv.FormatInt(u.ID, 10)
	}
	return c.RealIP()
}

// Verify checks a signed verification link and marks the email verified.
func Verify(s *services.Services) echo.HandlerFunc {
	forbidden := echo.NewHTTPError(http.StatusForbidden, "Invalid or expired verification link.")
	return func(c *echo.Context) error {
		ctx := c.Request().Context()
		u, _ := models.CurrentUser(ctx)
		if c.Param("id") != strconv.FormatInt(u.ID, 10) || c.Param("hash") != jobs.EmailHash(u.Email) {
			return forbidden
		}
		if err := signed.New(s.Config.Key).Verify(c.Request().URL, time.Now()); err != nil {
			return forbidden
		}
		if u.EmailVerifiedAt != nil {
			return c.Redirect(http.StatusSeeOther, "/dashboard")
		}
		if err := models.MarkEmailVerified(ctx, s.DB, u.ID); err != nil {
			return err
		}
		web.Flash(c, s.Sessions, "success", "Email verified.")
		return c.Redirect(http.StatusSeeOther, "/dashboard")
	}
}
