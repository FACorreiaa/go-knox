package auth

import (
	"errors"
	"net/http"
	"strings"

	"github.com/labstack/echo/v5"

	"app/internal/accounts"
	"app/internal/auth"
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
		in := registerForm(c)
		ctx := c.Request().Context()
		u, errs, err := accounts.Register(ctx, s, in)
		if err != nil {
			return err
		}
		if len(errs) > 0 {
			return web.Render(c, http.StatusUnprocessableEntity,
				authviews.Register(web.NewPage(c, s, "Register"), in.Name, in.Email, errs))
		}
		if err := auth.Login(ctx, s.Sessions, u, false, s.Config.SessionRememberLifetime); err != nil {
			return err
		}
		web.Flash(c, s.Sessions, "success", "Welcome!")
		return c.Redirect(http.StatusSeeOther, "/dashboard")
	}
}

// registerForm reads the registration form. Name and email come back
// normalised, so a re-rendered form shows what was checked.
func registerForm(c *echo.Context) accounts.RegisterInput {
	return accounts.RegisterInput{
		Name:                 strings.TrimSpace(bodyValue(c, "name")),
		Email:                accounts.NormalizeEmail(bodyValue(c, "email")),
		Password:             bodyValue(c, "password"),
		PasswordConfirmation: bodyValue(c, "password_confirmation"),
	}
}

// ShowLogin renders the login form.
func ShowLogin(s *services.Services) echo.HandlerFunc {
	return func(c *echo.Context) error {
		return web.Render(c, http.StatusOK, authviews.Login(web.NewPage(c, s, "Log in"), "", ""))
	}
}

// Login checks the credentials and starts a session. Unknown email and wrong
// password give the same answer.
func Login(s *services.Services) echo.HandlerFunc {
	return func(c *echo.Context) error {
		ctx := c.Request().Context()
		in := loginForm(c)
		u, err := auth.Attempt(ctx, s.DB, in.Email, in.Password)
		if errors.Is(err, auth.ErrInvalidCredentials) {
			return web.Render(c, http.StatusUnprocessableEntity,
				authviews.Login(web.NewPage(c, s, "Log in"), in.Email, "These credentials do not match our records."))
		}
		if err != nil {
			return err
		}
		if err := auth.Login(ctx, s.Sessions, u, in.Remember, s.Config.SessionRememberLifetime); err != nil {
			return err
		}
		return c.Redirect(http.StatusSeeOther, auth.Intended(ctx, s.Sessions, "/dashboard"))
	}
}

// loginInput is the login form.
type loginInput struct {
	Email, Password string
	Remember        bool
}

// loginForm reads the login form, with the email normalised.
func loginForm(c *echo.Context) loginInput {
	return loginInput{
		Email:    accounts.NormalizeEmail(bodyValue(c, "email")),
		Password: bodyValue(c, "password"),
		Remember: bodyValue(c, "remember") == "on",
	}
}

// ShowForgotPassword renders the "email me a reset link" form.
func ShowForgotPassword(s *services.Services) echo.HandlerFunc {
	return func(c *echo.Context) error {
		return web.Render(c, http.StatusOK, authviews.ForgotPassword(web.NewPage(c, s, "Forgot password"), "", ""))
	}
}

// ForgotPassword queues a reset mail for any well-formed email and answers
// the same way whether or not the address is registered.
func ForgotPassword(s *services.Services) echo.HandlerFunc {
	return func(c *echo.Context) error {
		email := forgotForm(c)
		errs, err := accounts.RequestPasswordReset(c.Request().Context(), s, email)
		if err != nil {
			return err
		}
		if len(errs) > 0 {
			return web.Render(c, http.StatusUnprocessableEntity,
				authviews.ForgotPassword(web.NewPage(c, s, "Forgot password"), email, errs["email"]))
		}
		web.Flash(c, s.Sessions, "status", accounts.ForgotStatus)
		return c.Redirect(http.StatusSeeOther, "/forgot-password")
	}
}

// forgotForm reads the forgot-password form's normalised email.
func forgotForm(c *echo.Context) string {
	return accounts.NormalizeEmail(bodyValue(c, "email"))
}

// ShowResetPassword renders the new-password form for a link from the mail.
func ShowResetPassword(s *services.Services) echo.HandlerFunc {
	return func(c *echo.Context) error {
		email := accounts.NormalizeEmail(c.QueryParam("email"))
		return web.Render(c, http.StatusOK,
			authviews.ResetPassword(web.NewPage(c, s, "Reset password"), c.Param("token"), email, nil))
	}
}

// ResetPassword checks the token and sets the new password. On success it
// sends the user to /login; it never logs them in.
func ResetPassword(s *services.Services) echo.HandlerFunc {
	return func(c *echo.Context) error {
		in := resetForm(c)
		errs, err := accounts.ResetPassword(c.Request().Context(), s, in)
		if err != nil {
			return err
		}
		if len(errs) > 0 {
			return web.Render(c, http.StatusUnprocessableEntity,
				authviews.ResetPassword(web.NewPage(c, s, "Reset password"), in.Token, in.Email, errs))
		}
		web.Flash(c, s.Sessions, "status", "Your password has been reset.")
		return c.Redirect(http.StatusSeeOther, "/login")
	}
}

// resetForm reads the new-password form, with the email normalised.
func resetForm(c *echo.Context) accounts.ResetInput {
	return accounts.ResetInput{
		Token:                bodyValue(c, "token"),
		Email:                accounts.NormalizeEmail(bodyValue(c, "email")),
		Password:             bodyValue(c, "password"),
		PasswordConfirmation: bodyValue(c, "password_confirmation"),
	}
}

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

// bodyValue returns the form field key from the request body only, never
// from the URL query, so a handler reads the same email as web.KeyIPEmail.
func bodyValue(c *echo.Context, key string) string {
	return c.Request().PostFormValue(key)
}
