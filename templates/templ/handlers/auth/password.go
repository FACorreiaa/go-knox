package auth

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/labstack/echo/v5"

	"app/internal/auth"
	"app/internal/web"
	"app/jobs"
	"app/models"
	"app/services"
	authviews "app/views/auth"
)

const forgotStatus = "If that email is registered, we have sent a password reset link."

// ShowForgotPassword renders the "email me a reset link" form.
func ShowForgotPassword(s *services.Services) echo.HandlerFunc {
	return func(c *echo.Context) error {
		return web.Render(c, http.StatusOK, authviews.ForgotPassword(web.NewPage(c, s, "Forgot password"), "", ""))
	}
}

// ForgotPassword queues a reset mail for any well-formed email and answers
// the same way whether or not the address is registered. The worker does the
// user lookup, so this handler does identical work in both cases.
func ForgotPassword(s *services.Services) echo.HandlerFunc {
	return func(c *echo.Context) error {
		email := strings.ToLower(strings.TrimSpace(c.FormValue("email")))
		if msg := validateEmail(email); msg != "" {
			return web.Render(c, http.StatusUnprocessableEntity,
				authviews.ForgotPassword(web.NewPage(c, s, "Forgot password"), email, msg))
		}
		if _, err := s.Queue.Insert(c.Request().Context(), jobs.SendPasswordResetArgs{Email: email}, nil); err != nil {
			return err
		}
		web.Flash(c, s.Sessions, "status", forgotStatus)
		return c.Redirect(http.StatusSeeOther, "/forgot-password")
	}
}

// ShowResetPassword renders the new-password form for a link from the mail.
func ShowResetPassword(s *services.Services) echo.HandlerFunc {
	return func(c *echo.Context) error {
		email := strings.ToLower(strings.TrimSpace(c.QueryParam("email")))
		return web.Render(c, http.StatusOK,
			authviews.ResetPassword(web.NewPage(c, s, "Reset password"), c.Param("token"), email, nil))
	}
}

// ResetPassword checks the token and sets the new password. On success it
// sends the user to /login; it never logs them in.
func ResetPassword(s *services.Services) echo.HandlerFunc {
	return func(c *echo.Context) error {
		token := c.FormValue("token")
		email := strings.ToLower(strings.TrimSpace(c.FormValue("email")))
		password := c.FormValue("password")

		errs := authviews.FormErrors{}
		if msg := validateEmail(email); msg != "" {
			errs["email"] = msg
		}
		if msg := validatePassword(password, c.FormValue("password_confirmation")); msg != "" {
			errs["password"] = msg
		}
		if len(errs) == 0 {
			switch err := resetPassword(c.Request().Context(), s, email, token, password); {
			case errors.Is(err, auth.ErrInvalidResetToken):
				errs["email"] = "This password reset token is invalid."
			case err != nil:
				return err
			default:
				web.Flash(c, s.Sessions, "status", "Your password has been reset.")
				return c.Redirect(http.StatusSeeOther, "/login")
			}
		}
		return web.Render(c, http.StatusUnprocessableEntity,
			authviews.ResetPassword(web.NewPage(c, s, "Reset password"), token, email, errs))
	}
}

// resetPassword is the whole reset transaction: consume the token, hash,
// update the password (which bumps session_version). Anything that fails
// rolls the token back. Add further steps here, before the commit.
func resetPassword(ctx context.Context, s *services.Services, email, token, password string) error {
	tx, err := s.DB.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if err := auth.ConsumeResetToken(ctx, tx, email, token); err != nil {
		return err
	}
	hash, err := auth.HashPassword(password)
	if err != nil {
		return err
	}
	u, err := models.FindUserByEmail(ctx, tx, email)
	if errors.Is(err, models.ErrNotFound) {
		return auth.ErrInvalidResetToken
	}
	if err != nil {
		return err
	}
	if err := models.UpdatePassword(ctx, tx, u.ID, hash); err != nil {
		return err
	}
	// A reset also revokes every API token.
	if err := models.DeleteUserTokens(ctx, tx, u.ID); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
