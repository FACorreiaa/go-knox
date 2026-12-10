package jobs

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/riverqueue/river"

	"app/internal/auth"
	"app/internal/mail"
	"app/internal/signed"
	"app/models"
	mailviews "app/views/mail"
)

// VerificationLinkLifetime is how long a verification link stays valid.
const VerificationLinkLifetime = 60 * time.Minute

// SendVerificationEmailArgs carries the user id only; the worker signs the
// link itself, so no link is ever stored in the queue. Reminder changes the
// subject only.
type SendVerificationEmailArgs struct {
	UserID   int64 `json:"user_id"`
	Reminder bool  `json:"reminder,omitempty"`
}

func (SendVerificationEmailArgs) Kind() string { return "send_verification_email" }

// EmailHash is the hash segment of a verification link: hex(sha256(lower(email))).
func EmailHash(email string) string {
	sum := sha256.Sum256([]byte(strings.ToLower(email)))
	return hex.EncodeToString(sum[:])
}

// SendVerificationEmailWorker mails a signed verification link.
type SendVerificationEmailWorker struct {
	river.WorkerDefaults[SendVerificationEmailArgs]
	Deps Deps
}

func (w *SendVerificationEmailWorker) Work(ctx context.Context, job *river.Job[SendVerificationEmailArgs]) error {
	u, err := models.FindUser(ctx, w.Deps.DB, job.Args.UserID)
	if errors.Is(err, models.ErrNotFound) {
		return river.JobCancel(err)
	}
	if err != nil {
		return err
	}
	if u.EmailVerifiedAt != nil {
		return nil
	}

	base, err := url.Parse(w.Deps.Config.AppURL)
	if err != nil {
		return fmt.Errorf("APP_URL: %w", err)
	}
	// The signature covers the path a request for the link carries, which
	// starts with "/". JoinPath leaves a host-only URL's path relative.
	if base.Path == "" {
		base.Path = "/"
	}
	target := base.JoinPath("verify-email", strconv.FormatInt(u.ID, 10), EmailHash(u.Email))
	link := signed.New(w.Deps.Config.Key).Sign(*target, time.Now().Add(VerificationLinkLifetime))

	appName := w.Deps.Config.AppName
	var html bytes.Buffer
	if err := mailviews.VerifyEmail(appName, link).Render(ctx, &html); err != nil {
		return err
	}
	subject := "Verify your email address"
	if job.Args.Reminder {
		subject = "Reminder: verify your email address"
	}
	return w.Deps.Mail.Send(ctx, mail.Message{
		To:      u.Email,
		Subject: subject,
		Text:    mailviews.VerifyEmailText(appName, link),
		HTML:    html.String(),
	})
}

// SendPasswordResetArgs carries only the email. The worker looks the user up
// and creates the token, so the plaintext token never lands in river_job and
// the enqueueing handler does the same work for known and unknown addresses.
type SendPasswordResetArgs struct {
	Email string `json:"email"`
}

func (SendPasswordResetArgs) Kind() string { return "send_password_reset" }

// SendPasswordResetWorker mails a reset link to a registered address.
type SendPasswordResetWorker struct {
	river.WorkerDefaults[SendPasswordResetArgs]
	Deps Deps
}

func (w *SendPasswordResetWorker) Work(ctx context.Context, job *river.Job[SendPasswordResetArgs]) error {
	u, err := models.FindUserByEmail(ctx, w.Deps.DB, job.Args.Email)
	if errors.Is(err, models.ErrNotFound) {
		w.Deps.Log.Debug("password reset requested for unknown email")
		return nil
	}
	if err != nil {
		return err
	}
	token, err := auth.CreateResetToken(ctx, w.Deps.DB, u.Email)
	if err != nil {
		return err
	}
	base, err := url.Parse(w.Deps.Config.AppURL)
	if err != nil {
		return fmt.Errorf("APP_URL: %w", err)
	}
	link := base.JoinPath("/reset-password", token).String() + "?email=" + url.QueryEscape(strings.ToLower(u.Email))

	appName := w.Deps.Config.AppName
	var html bytes.Buffer
	if err := mailviews.ResetPassword(appName, link).Render(ctx, &html); err != nil {
		return err
	}
	return w.Deps.Mail.Send(ctx, mail.Message{
		To:      u.Email,
		Subject: "Reset your password",
		Text:    mailviews.ResetPasswordText(appName, link),
		HTML:    html.String(),
	})
}
