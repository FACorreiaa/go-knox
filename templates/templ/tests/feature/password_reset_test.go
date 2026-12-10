package feature_test

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"app/internal/auth"
	"app/jobs"
	"app/models"
	"app/tests"
)

const forgotFlash = "If that email is registered, we have sent a password reset link."

var resetLink = regexp.MustCompile(`https?://[^\s"<]+/reset-password/[^\s"<]+`)

func forgot(c *tests.Client, email string) *tests.Response {
	return c.PostForm("/forgot-password", url.Values{"email": {email}})
}

// requestResetLink asks for a reset and returns the link's path and query.
func requestResetLink(t *testing.T, c *tests.Client, email string) string {
	t.Helper()
	assertRedirect(t, forgot(c, email), "/forgot-password")
	c.DrainJobs()
	sent := c.Mail().Sent()
	if len(sent) != 1 {
		t.Fatalf("sent %d messages, want 1", len(sent))
	}
	if sent[0].Subject != "Reset your password" {
		t.Fatalf("subject = %q", sent[0].Subject)
	}
	raw := resetLink.FindString(sent[0].Text)
	if raw == "" {
		t.Fatalf("no link in %q", sent[0].Text)
	}
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	return u.RequestURI()
}

func resetForm(token, email, pw string) url.Values {
	return url.Values{"token": {token}, "email": {email}, "password": {pw}, "password_confirmation": {pw}}
}

func tokenOf(t *testing.T, link string) (token, email string) {
	t.Helper()
	u, err := url.Parse(link)
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimPrefix(u.Path, "/reset-password/"), u.Query().Get("email")
}

func TestForgotPasswordSameResponseForUnknownEmail(t *testing.T) {
	known := tests.New(t)
	createUser(t, func(u *models.User) { u.Email = "known@example.com" })
	kr := forgot(known, "known@example.com")
	known.DrainJobs()
	if n := len(known.Mail().Sent()); n != 1 {
		t.Fatalf("known: sent %d, want 1", n)
	}

	unknown := tests.New(t)
	ur := forgot(unknown, "nobody@example.com")
	unknown.DrainJobs()
	if n := len(unknown.Mail().Sent()); n != 0 {
		t.Fatalf("unknown: sent %d, want 0", n)
	}

	assertRedirect(t, kr, "/forgot-password")
	assertRedirect(t, ur, "/forgot-password")
	known.Get("/forgot-password").AssertOK().AssertSee(forgotFlash)
	unknown.Get("/forgot-password").AssertOK().AssertSee(forgotFlash)
}

func TestForgotPasswordInvalidEmail(t *testing.T) {
	c := tests.New(t)
	forgot(c, "not-an-email").AssertStatus(422)
	forgot(c, "").AssertStatus(422)
}

func TestResetPasswordFlow(t *testing.T) {
	c := tests.New(t)
	u := createUser(t, func(u *models.User) { u.Email = "ada@example.com" })
	link := requestResetLink(t, c, " Ada@Example.com ")
	c.Get(link).AssertOK().AssertSee("Reset password")
	token, email := tokenOf(t, link)
	if email != "ada@example.com" {
		t.Fatalf("email in link = %q", email)
	}
	assertRedirect(t, c.PostForm("/reset-password", resetForm(token, email, "brand new pass")), "/login")
	c.Get("/login").AssertOK().AssertSee("Your password has been reset.")

	ctx := context.Background()
	if _, err := auth.Attempt(ctx, tests.DB(t), u.Email, "brand new pass"); err != nil {
		t.Fatalf("new password: %v", err)
	}
	if _, err := auth.Attempt(ctx, tests.DB(t), u.Email, "password"); err == nil {
		t.Fatal("old password still works")
	}
}

func TestResetLogsOutOtherSessions(t *testing.T) {
	a := tests.New(t)
	u := createUser(t, verified, func(u *models.User) { u.Email = "ada@example.com" })
	tests.LoginAs(a, u, false)
	a.Get("/dashboard").AssertOK()

	b := tests.New(t)
	link := requestResetLink(t, b, u.Email)
	token, email := tokenOf(t, link)
	assertRedirect(t, b.PostForm("/reset-password", resetForm(token, email, "brand new pass")), "/login")

	assertRedirect(t, a.Get("/dashboard"), "/login")
}

func TestResetTokenRejects(t *testing.T) {
	cases := []struct {
		name  string
		setup func(t *testing.T, token, email string) (string, string)
	}{
		{"reused token", func(t *testing.T, token, email string) (string, string) {
			c := tests.New(t)
			assertRedirect(t, c.PostForm("/reset-password", resetForm(token, email, "first new pass")), "/login")
			return token, email
		}},
		{"wrong email", func(t *testing.T, token, email string) (string, string) {
			createUser(t, func(u *models.User) { u.Email = "other@example.com" })
			return token, "other@example.com"
		}},
		{"expired", func(t *testing.T, token, email string) (string, string) {
			if _, err := tests.DB(t).Exec(context.Background(),
				`UPDATE password_reset_tokens SET created_at = now() - interval '61 minutes'`); err != nil {
				t.Fatal(err)
			}
			return token, email
		}},
		{"garbage token", func(t *testing.T, token, email string) (string, string) {
			return "garbage", email
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			createUser(t, func(u *models.User) { u.Email = "ada@example.com" })
			c := tests.New(t)
			token, email := tokenOf(t, requestResetLink(t, c, "ada@example.com"))
			token, email = tc.setup(t, token, email)
			c.PostForm("/reset-password", resetForm(token, email, "attacker pass")).
				AssertStatus(422).AssertSee("This password reset token is invalid.")
			if _, err := auth.Attempt(context.Background(), tests.DB(t), "ada@example.com", "attacker pass"); err == nil {
				t.Fatal("password was changed")
			}
		})
	}
}

func TestResetPasswordTooLong(t *testing.T) {
	createUser(t, func(u *models.User) { u.Email = "ada@example.com" })
	c := tests.New(t)
	token, email := tokenOf(t, requestResetLink(t, c, "ada@example.com"))
	c.PostForm("/reset-password", resetForm(token, email, strings.Repeat("a", 73))).AssertStatus(422)
	// Validation failed, so the token must still work.
	assertRedirect(t, c.PostForm("/reset-password", resetForm(token, email, strings.Repeat("a", 72))), "/login")
}

func TestResetPasswordValidation(t *testing.T) {
	createUser(t, func(u *models.User) { u.Email = "ada@example.com" })
	c := tests.New(t)
	token, email := tokenOf(t, requestResetLink(t, c, "ada@example.com"))
	c.PostForm("/reset-password", resetForm(token, email, "short")).AssertStatus(422)
	f := resetForm(token, email, "long enough pw")
	f.Set("password_confirmation", "different")
	c.PostForm("/reset-password", f).AssertStatus(422).AssertSee("The password confirmation does not match.")
}

func TestForgotPasswordThrottled(t *testing.T) {
	c := tests.New(t)
	for i := 0; i < 3; i++ {
		assertRedirect(t, forgot(c, "ada@example.com"), "/forgot-password")
	}
	forgot(c, "ada@example.com").AssertStatus(429)
}

func TestForgotPasswordRejectsInvalidEmail(t *testing.T) {
	c := tests.New(t)
	for _, email := range []string{"a@", "@b", "Name <a@b.c>"} {
		forgot(c, email).AssertStatus(http.StatusUnprocessableEntity).
			AssertSee("The email must be a valid email address.")
	}
}

func TestForgotPasswordRateLimitedPerIP(t *testing.T) {
	c := tests.New(t)
	for i := 0; i < 30; i++ {
		assertRedirect(t, forgot(c, fmt.Sprintf("user%d@example.com", i)), "/forgot-password")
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

func TestResetTokenNotInJobArgs(t *testing.T) {
	c := tests.New(t)
	createUser(t, func(u *models.User) { u.Email = "ada@example.com" })
	assertRedirect(t, forgot(c, "ada@example.com"), "/forgot-password")
	var args string
	if err := tests.DB(t).QueryRow(context.Background(),
		`SELECT args::text FROM river_job WHERE kind = 'send_password_reset'`).Scan(&args); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(args, "ada@example.com") || strings.Contains(strings.ToLower(args), "token") {
		t.Fatalf("args = %s", args)
	}
}

func TestResetRevokesAPITokens(t *testing.T) {
	c := tests.New(t)
	u := createUser(t, func(u *models.User) { u.Email = "ada@example.com" })
	tok := issueToken(t, c, u.Email, "password")
	bearer(c, tok).GetJSON("/api/user").AssertOK()

	link := requestResetLink(t, c, u.Email)
	token, email := tokenOf(t, link)
	assertRedirect(t, c.PostForm("/reset-password", resetForm(token, email, "brand new pass")), "/login")

	bearer(c, tok).GetJSON("/api/user").AssertStatus(401)
}

// The forgot-password form is read from the body only: an ?email= in the URL
// is ignored, matching the per-email throttle key.
func TestForgotPasswordReadsTheBodyNotTheQuery(t *testing.T) {
	c := tests.New(t)
	u := createUser(t, verified)
	c.PostForm("/forgot-password?email="+url.QueryEscape(u.Email), url.Values{}).
		AssertStatus(http.StatusUnprocessableEntity)
}
