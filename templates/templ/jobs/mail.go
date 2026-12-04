package jobs

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/riverqueue/river"

	"app/internal/mail"
	"app/internal/signed"
	"app/models"
	mailviews "app/views/mail"
)

// VerificationLinkLifetime is how long a verification link stays valid.
const VerificationLinkLifetime = 60 * time.Minute

// SendVerificationEmailArgs carries the user id only; the worker signs the
// link itself, so no link is ever stored in the queue.
type SendVerificationEmailArgs struct {
	UserID int64 `json:"user_id"`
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
	base.Path = fmt.Sprintf("/verify-email/%d/%s", u.ID, EmailHash(u.Email))
	link := signed.New(w.Deps.Config.Key).Sign(*base, time.Now().Add(VerificationLinkLifetime))

	appName := w.Deps.Config.AppName
	var html bytes.Buffer
	if err := mailviews.VerifyEmail(appName, link).Render(ctx, &html); err != nil {
		return err
	}
	return w.Deps.Mail.Send(ctx, mail.Message{
		To:      u.Email,
		Subject: "Verify your email address",
		Text:    mailviews.VerifyEmailText(appName, link),
		HTML:    html.String(),
	})
}
