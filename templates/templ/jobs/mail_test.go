package jobs_test

import (
	"bytes"
	"context"
	"log/slog"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"
	"github.com/riverqueue/river/rivertest"

	"app/config"
	"app/database/factories"
	"app/internal/signed"
	"app/jobs"
	"app/models"
	"app/tests"
)

func verificationWorker(t *testing.T, m *tests.FakeMailer) (*rivertest.Worker[jobs.SendVerificationEmailArgs, pgx.Tx], pgx.Tx) {
	t.Helper()
	return verificationWorkerWith(t, m, tests.Config())
}

func verificationWorkerWith(t *testing.T, m *tests.FakeMailer, cfg config.Config) (*rivertest.Worker[jobs.SendVerificationEmailArgs, pgx.Tx], pgx.Tx) {
	t.Helper()
	ctx := context.Background()
	pool := tests.DB(t)
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tx.Rollback(ctx) })
	w := &jobs.SendVerificationEmailWorker{Deps: jobs.Deps{
		Config: cfg, DB: pool, Mail: m,
		Log: slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil)),
	}}
	return rivertest.NewWorker(t, riverpgxv5.New(pool), &river.Config{}, w), tx
}

func TestVerificationWorkerSkipsVerifiedUser(t *testing.T) {
	ctx := context.Background()
	m := &tests.FakeMailer{}
	now := time.Now()
	u, err := factories.CreateUser(ctx, tests.DB(t), func(u *models.User) { u.EmailVerifiedAt = &now })
	if err != nil {
		t.Fatal(err)
	}
	w, tx := verificationWorker(t, m)
	if _, err := w.Work(ctx, t, tx, jobs.SendVerificationEmailArgs{UserID: u.ID}, nil); err != nil {
		t.Fatal(err)
	}
	if n := len(m.Sent()); n != 0 {
		t.Fatalf("sent %d messages for a verified user", n)
	}
}

func TestVerificationWorkerCancelsMissingUser(t *testing.T) {
	ctx := context.Background()
	m := &tests.FakeMailer{}
	w, tx := verificationWorker(t, m)
	res, err := w.Work(ctx, t, tx, jobs.SendVerificationEmailArgs{UserID: 987654}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if res.EventKind != river.EventKindJobCancelled {
		t.Fatalf("event = %v, want cancelled", res.EventKind)
	}
	if len(m.Sent()) != 0 {
		t.Fatal("mail sent")
	}
}

// The link keeps APP_URL's path, and its signature covers the path as a
// request for the link would carry it.
func TestVerificationLinkJoinsAppURL(t *testing.T) {
	ctx := context.Background()
	for _, appURL := range []string{"http://app.test", "http://app.test/", "http://app.test/sub"} {
		t.Run(appURL, func(t *testing.T) {
			u, err := factories.CreateUser(ctx, tests.DB(t))
			if err != nil {
				t.Fatal(err)
			}
			cfg := tests.Config()
			cfg.AppURL = appURL
			m := &tests.FakeMailer{}
			w, tx := verificationWorkerWith(t, m, cfg)
			if _, err := w.Work(ctx, t, tx, jobs.SendVerificationEmailArgs{UserID: u.ID}, nil); err != nil {
				t.Fatal(err)
			}
			sent := m.Sent()
			if len(sent) != 1 {
				t.Fatalf("sent %d messages", len(sent))
			}
			raw := verificationLink.FindString(sent[0].Text)
			want := strings.TrimSuffix(appURL, "/") + "/verify-email/" + strconv.FormatInt(u.ID, 10) + "/" + jobs.EmailHash(u.Email) + "?"
			if !strings.HasPrefix(raw, want) {
				t.Fatalf("link %q, want prefix %q", raw, want)
			}
			link, err := url.Parse(raw)
			if err != nil {
				t.Fatal(err)
			}
			if err := signed.New(cfg.Key).Verify(link, time.Now()); err != nil {
				t.Fatalf("link %q does not verify: %v", raw, err)
			}
		})
	}
}

var verificationLink = regexp.MustCompile(`https?://\S+`)
