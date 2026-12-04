// Package auth serves registration, login and logout.
package auth

import (
	"context"
	"errors"
	"net/http"
	"net/mail"
	"strings"

	"github.com/labstack/echo/v5"

	"app/events"
	"app/internal/auth"
	ievents "app/internal/events"
	"app/internal/web"
	"app/models"
	"app/services"
	authviews "app/views/auth"
)

// ShowRegister renders the registration form.
func ShowRegister(s *services.Services) echo.HandlerFunc {
	return func(c *echo.Context) error {
		return web.Render(c, http.StatusOK, authviews.Register(web.NewPage(c, s, "Register"), "", "", nil))
	}
}

// Register validates the form, creates the user and logs them in.
func Register(s *services.Services) echo.HandlerFunc {
	return func(c *echo.Context) error {
		name := strings.TrimSpace(c.FormValue("name"))
		email := strings.ToLower(strings.TrimSpace(c.FormValue("email")))
		password := c.FormValue("password")

		errs := authviews.FormErrors{}
		if name == "" {
			errs["name"] = "The name field is required."
		}
		if msg := validateEmail(email); msg != "" {
			errs["email"] = msg
		}
		if msg := validatePassword(password, c.FormValue("password_confirmation")); msg != "" {
			errs["password"] = msg
		}

		ctx := c.Request().Context()
		if len(errs) == 0 {
			hash, err := auth.HashPassword(password)
			if err != nil {
				return err
			}
			u := &models.User{Name: name, Email: email, Password: hash}
			switch err := createAndQueue(ctx, s, u); {
			case errors.Is(err, models.ErrEmailTaken):
				errs["email"] = "The email has already been taken."
			case err != nil:
				return err
			default:
				if err := auth.Login(ctx, s.Sessions, u, false, s.Config.SessionRememberLifetime); err != nil {
					return err
				}
				web.Flash(c, s.Sessions, "success", "Welcome!")
				return c.Redirect(http.StatusSeeOther, "/dashboard")
			}
		}
		return web.Render(c, http.StatusUnprocessableEntity, authviews.Register(web.NewPage(c, s, "Register"), name, email, errs))
	}
}

// createAndQueue creates u and dispatches UserRegistered in one
// transaction, so a user never exists without its queued listeners (nor the
// listeners without the user).
func createAndQueue(ctx context.Context, s *services.Services, u *models.User) error {
	tx, err := s.DB.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := models.CreateUser(ctx, tx, u); err != nil {
		return err
	}
	if err := ievents.DispatchTx(ctx, s.Events, tx, events.UserRegistered{UserID: u.ID}); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// validateEmail returns the first problem with a normalised (trimmed,
// lowercased) email, or "". The email must be a bare RFC 5322 address that
// net/mail gives back unchanged, so a display name ("Ada <a@b.c>") is refused.
func validateEmail(email string) string {
	switch {
	case email == "":
		return "The email field is required."
	case !isBareAddress(email):
		return "The email must be a valid email address."
	case len(email) > 255:
		return "The email must not be greater than 255 characters."
	}
	return ""
}

func isBareAddress(email string) bool {
	addr, err := mail.ParseAddress(email)
	return err == nil && addr.Name == "" && addr.Address == email
}

// validatePassword applies the 8..72 byte and confirmation rules shared by
// registration and password reset. It returns the first problem, or "".
func validatePassword(password, confirmation string) string {
	switch {
	case len(password) < 8:
		return "The password must be at least 8 characters."
	case len(password) > 72:
		return "The password must not be greater than 72 bytes."
	case password != confirmation:
		return "The password confirmation does not match."
	}
	return ""
}
