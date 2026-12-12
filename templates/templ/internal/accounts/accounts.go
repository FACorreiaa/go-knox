// Package accounts holds the account logic every UI shares: validation,
// registration and password reset. It knows nothing about views; handlers
// bind the input, call it and render the result.
package accounts

import (
	"context"
	"errors"
	"net/mail"
	"strings"

	"app/events"
	"app/internal/auth"
	ievents "app/internal/events"
	"app/jobs"
	"app/models"
	"app/services"
)

// ForgotStatus is the flash shown after a reset request, whether or not the
// address is registered.
const ForgotStatus = "If that email is registered, we have sent a password reset link."

// WelcomeStatus is the flash shown after registering.
const WelcomeStatus = "Welcome!"

// ResetStatus is the flash shown on the login page after a password reset.
const ResetStatus = "Your password has been reset."

// FailedLogin is the error a failed login shows, for an unknown email and a
// wrong password alike.
const FailedLogin = "These credentials do not match our records."

// FormErrors maps a field name to its first error message.
type FormErrors map[string]string

// NormalizeEmail trims and lowercases an email.
func NormalizeEmail(email string) string {
	return strings.ToLower(strings.TrimSpace(email))
}

// RegisterInput is the registration form.
type RegisterInput struct{ Name, Email, Password, PasswordConfirmation string }

// Register validates in, creates the user and queues its UserRegistered
// listeners. A validation or domain failure gives non-empty FormErrors and a
// nil user; error is only for an infrastructure failure.
func Register(ctx context.Context, s *services.Services, in RegisterInput) (*models.User, FormErrors, error) {
	name := strings.TrimSpace(in.Name)
	email := NormalizeEmail(in.Email)

	errs := FormErrors{}
	if name == "" {
		errs["name"] = "The name field is required."
	}
	if msg := ValidateEmail(email); msg != "" {
		errs["email"] = msg
	}
	if msg := ValidatePassword(in.Password, in.PasswordConfirmation); msg != "" {
		errs["password"] = msg
	}
	if len(errs) > 0 {
		return nil, errs, nil
	}

	hash, err := auth.HashPassword(in.Password)
	if err != nil {
		return nil, nil, err
	}
	u := &models.User{Name: name, Email: email, Password: hash}
	switch err := createAndQueue(ctx, s, u); {
	case errors.Is(err, models.ErrEmailTaken):
		return nil, FormErrors{"email": "The email has already been taken."}, nil
	case err != nil:
		return nil, nil, err
	}
	return u, nil, nil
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

// RequestPasswordReset queues a reset mail for any well-formed email. It does
// the same work whether or not the address is registered: the worker does the
// user lookup.
func RequestPasswordReset(ctx context.Context, s *services.Services, email string) (FormErrors, error) {
	email = NormalizeEmail(email)
	if msg := ValidateEmail(email); msg != "" {
		return FormErrors{"email": msg}, nil
	}
	if _, err := s.Queue.Insert(ctx, jobs.SendPasswordResetArgs{Email: email}, nil); err != nil {
		return nil, err
	}
	return nil, nil
}

// ResetInput is the new-password form.
type ResetInput struct{ Token, Email, Password, PasswordConfirmation string }

// ResetPassword checks the token and sets the new password. It never logs
// the user in.
func ResetPassword(ctx context.Context, s *services.Services, in ResetInput) (FormErrors, error) {
	email := NormalizeEmail(in.Email)

	errs := FormErrors{}
	if msg := ValidateEmail(email); msg != "" {
		errs["email"] = msg
	}
	if msg := ValidatePassword(in.Password, in.PasswordConfirmation); msg != "" {
		errs["password"] = msg
	}
	if len(errs) > 0 {
		return errs, nil
	}

	switch err := resetPassword(ctx, s, email, in.Token, in.Password); {
	case errors.Is(err, auth.ErrInvalidResetToken):
		return FormErrors{"email": "This password reset token is invalid."}, nil
	case err != nil:
		return nil, err
	}
	return nil, nil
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

// ValidateEmail returns the first problem with a normalised (trimmed,
// lowercased) email, or "". The email must be a bare RFC 5322 address that
// net/mail gives back unchanged, so a display name ("Ada <a@b.c>") is refused.
func ValidateEmail(email string) string {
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

// ValidatePassword applies the 8..72 byte and confirmation rules shared by
// registration and password reset. It returns the first problem, or "".
func ValidatePassword(password, confirmation string) string {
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
