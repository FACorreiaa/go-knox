package jobs_test

import (
	"bytes"
	"context"
	"log/slog"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"
	"github.com/riverqueue/river/rivertest"

	"app/database/factories"
	"app/jobs"
	"app/models"
	"app/tests"
)

func verificationWorker(t *testing.T, m *tests.FakeMailer) (*rivertest.Worker[jobs.SendVerificationEmailArgs, pgx.Tx], pgx.Tx) {
	t.Helper()
	ctx := context.Background()
	pool := tests.DB(t)
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tx.Rollback(ctx) })
	w := &jobs.SendVerificationEmailWorker{Deps: jobs.Deps{
		Config: tests.Config(), DB: pool, Mail: m,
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
