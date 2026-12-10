package auth

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/labstack/echo/v5"
	"github.com/romsar/gonertia/v3"

	"app/internal/accounts"
	"app/internal/auth"
	"app/internal/web"
	"app/models"
	"app/services"
)

// The POST handlers bind the request body only (web.Bind): JSON from
// Inertia, or a plain form. A failure goes back to the form with
// props.errors (a 303, never a 422: Inertia needs a redirect); a success
// redirects and flashes as the Templ UI does.

// ShowRegister renders the registration form.
func ShowRegister(s *services.Services) echo.HandlerFunc {
	return func(c *echo.Context) error {
		return web.Page(c, s, "Auth/Register", nil)
	}
}

// registerInput is the registration form.
type registerInput struct {
	Name                 string `json:"name" form:"name"`
	Email                string `json:"email" form:"email"`
	Password             string `json:"password" form:"password"`
	PasswordConfirmation string `json:"password_confirmation" form:"password_confirmation"`
}

// Register validates the form, creates the user and logs them in.
func Register(s *services.Services) echo.HandlerFunc {
	return func(c *echo.Context) error {
		var in registerInput
		if err := web.Bind(c, &in); err != nil {
			return err
		}
		ctx := c.Request().Context()
		u, errs, err := accounts.Register(ctx, s, accounts.RegisterInput{
			Name:                 strings.TrimSpace(in.Name),
			Email:                accounts.NormalizeEmail(in.Email),
			Password:             in.Password,
			PasswordConfirmation: in.PasswordConfirmation,
		})
		if err != nil {
			return err
		}
		if len(errs) > 0 {
			return web.Back(c, s, errs)
		}
		if err := auth.Login(ctx, s.Sessions, u, false, s.Config.SessionRememberLifetime); err != nil {
			return err
		}
		web.Flash(c, s.Sessions, "success", accounts.WelcomeStatus)
		return c.Redirect(http.StatusSeeOther, "/dashboard")
	}
}

// ShowLogin renders the login form.
func ShowLogin(s *services.Services) echo.HandlerFunc {
	return func(c *echo.Context) error {
		return web.Page(c, s, "Auth/Login", nil)
	}
}

// loginInput is the login form.
type loginInput struct {
	Email    string   `json:"email" form:"email"`
	Password string   `json:"password" form:"password"`
	Remember checkbox `json:"remember" form:"remember"`
}

// Login checks the credentials and starts a session. Unknown email and wrong
// password give the same answer.
func Login(s *services.Services) echo.HandlerFunc {
	return func(c *echo.Context) error {
		var in loginInput
		if err := web.Bind(c, &in); err != nil {
			return err
		}
		ctx := c.Request().Context()
		u, err := auth.Attempt(ctx, s.DB, accounts.NormalizeEmail(in.Email), in.Password)
		if errors.Is(err, auth.ErrInvalidCredentials) {
			return web.Back(c, s, accounts.FormErrors{"email": accounts.FailedLogin})
		}
		if err != nil {
			return err
		}
		if err := auth.Login(ctx, s.Sessions, u, bool(in.Remember), s.Config.SessionRememberLifetime); err != nil {
			return err
		}
		return c.Redirect(http.StatusSeeOther, auth.Intended(ctx, s.Sessions, "/dashboard"))
	}
}

// ShowForgotPassword renders the "email me a reset link" form.
func ShowForgotPassword(s *services.Services) echo.HandlerFunc {
	return func(c *echo.Context) error {
		return web.Page(c, s, "Auth/ForgotPassword", nil)
	}
}

// forgotInput is the forgot-password form.
type forgotInput struct {
	Email string `json:"email" form:"email"`
}

// ForgotPassword queues a reset mail for any well-formed email and answers
// the same way whether or not the address is registered.
func ForgotPassword(s *services.Services) echo.HandlerFunc {
	return func(c *echo.Context) error {
		var in forgotInput
		if err := web.Bind(c, &in); err != nil {
			return err
		}
		errs, err := accounts.RequestPasswordReset(c.Request().Context(), s, accounts.NormalizeEmail(in.Email))
		if err != nil {
			return err
		}
		if len(errs) > 0 {
			return web.Back(c, s, errs)
		}
		web.Flash(c, s.Sessions, "status", accounts.ForgotStatus)
		return c.Redirect(http.StatusSeeOther, "/forgot-password")
	}
}

// ShowResetPassword renders the new-password form for a link from the mail.
func ShowResetPassword(s *services.Services) echo.HandlerFunc {
	return func(c *echo.Context) error {
		return web.Page(c, s, "Auth/ResetPassword", gonertia.Props{
			"token": c.Param("token"),
			"email": accounts.NormalizeEmail(c.QueryParam("email")),
		})
	}
}

// resetInput is the new-password form.
type resetInput struct {
	Token                string `json:"token" form:"token"`
	Email                string `json:"email" form:"email"`
	Password             string `json:"password" form:"password"`
	PasswordConfirmation string `json:"password_confirmation" form:"password_confirmation"`
}

// ResetPassword checks the token and sets the new password. On success it
// sends the user to /login; it never logs them in.
func ResetPassword(s *services.Services) echo.HandlerFunc {
	return func(c *echo.Context) error {
		var in resetInput
		if err := web.Bind(c, &in); err != nil {
			return err
		}
		errs, err := accounts.ResetPassword(c.Request().Context(), s, accounts.ResetInput{
			Token:                in.Token,
			Email:                accounts.NormalizeEmail(in.Email),
			Password:             in.Password,
			PasswordConfirmation: in.PasswordConfirmation,
		})
		if err != nil {
			return err
		}
		if len(errs) > 0 {
			return web.Back(c, s, errs)
		}
		web.Flash(c, s.Sessions, "status", accounts.ResetStatus)
		return c.Redirect(http.StatusSeeOther, "/login")
	}
}

// ShowVerifyNotice renders the "check your email" page with a resend button.
func ShowVerifyNotice(s *services.Services) echo.HandlerFunc {
	return func(c *echo.Context) error {
		u, _ := models.CurrentUser(c.Request().Context())
		if u.EmailVerifiedAt != nil {
			return c.Redirect(http.StatusSeeOther, "/dashboard")
		}
		return web.Page(c, s, "Auth/VerifyEmail", nil)
	}
}

// checkbox is a boolean field such as "remember me": JSON true from
// Inertia, or a checked HTML checkbox's "on" (also "true" or "1") from a
// plain form. Anything else is false.
type checkbox bool

// UnmarshalParam reads a form value (echo's BindUnmarshaler).
func (b *checkbox) UnmarshalParam(v string) error {
	*b = checkbox(isChecked(v))
	return nil
}

// UnmarshalJSON reads a JSON bool, or a string as a form value.
func (b *checkbox) UnmarshalJSON(data []byte) error {
	var v any
	if err := json.Unmarshal(data, &v); err != nil {
		return err
	}
	switch v := v.(type) {
	case bool:
		*b = checkbox(v)
	case string:
		*b = checkbox(isChecked(v))
	default:
		*b = false
	}
	return nil
}

func isChecked(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "on", "true", "1":
		return true
	}
	return false
}
