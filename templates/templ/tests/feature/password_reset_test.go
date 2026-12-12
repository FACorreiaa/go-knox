package feature_test

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"testing"

	"app/jobs"
	"app/tests"
)

func TestForgotPasswordThrottled(t *testing.T) {
	c := tests.New(t)
	for i := 0; i < 3; i++ {
		assertNotThrottled(t, forgot(c, "ada@example.com"))
	}
	forgot(c, "ada@example.com").AssertStatus(429)
}

func TestForgotPasswordRateLimitedPerIP(t *testing.T) {
	c := tests.New(t)
	for i := 0; i < 30; i++ {
		assertNotThrottled(t, forgot(c, fmt.Sprintf("user%d@example.com", i)))
	}
	forgot(c, "user30@example.com").AssertStatus(http.StatusTooManyRequests)
}

func TestPruneResetTokens(t *testing.T) {
	ctx := context.Background()
	db := tests.DB(t)
	if _, err := db.Exec(ctx, `INSERT INTO password_reset_tokens (email, token_hash, created_at) VALUES
		('old@example.com', '\x00', now() - interval '61 minutes'),
		('new@example.com', '\x00', now())`); err != nil {
		t.Fatal(err)
	}
	w := &jobs.PruneResetTokensWorker{Deps: jobs.Deps{DB: db}}
	if err := w.Work(ctx, nil); err != nil {
		t.Fatal(err)
	}
	var emails []string
	rows, err := db.Query(ctx, `SELECT email FROM password_reset_tokens`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var e string
		if err := rows.Scan(&e); err != nil {
			t.Fatal(err)
		}
		emails = append(emails, e)
	}
	if len(emails) != 1 || emails[0] != "new@example.com" {
		t.Fatalf("remaining = %v", emails)
	}
}

// The forgot-password form is read from the body only: an ?email= in the URL
// queues no mail, matching the per-email throttle key.
func TestForgotPasswordIgnoresQueryEmail(t *testing.T) {
	c := tests.New(t)
	u := createUser(t, verified)
	c.PostForm("/forgot-password?email="+url.QueryEscape(u.Email), url.Values{})
	var n int
	if err := tests.DB(t).QueryRow(context.Background(),
		`SELECT count(*) FROM river_job WHERE kind = 'send_password_reset'`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatalf("%d reset mails queued for the query's email", n)
	}
}
