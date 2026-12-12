// Helpers shared by the feature tests of every UI.
package feature_test

import (
	"context"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"app/database/factories"
	"app/models"
	"app/tests"
)

func createUser(t *testing.T, overrides ...func(*models.User)) *models.User {
	t.Helper()
	u, err := factories.CreateUser(context.Background(), tests.DB(t), overrides...)
	if err != nil {
		t.Fatal(err)
	}
	return u
}

func verified(u *models.User) {
	now := time.Now()
	u.EmailVerifiedAt = &now
}

func assertRedirect(t *testing.T, r *tests.Response, to string) {
	t.Helper()
	r.AssertStatus(http.StatusSeeOther)
	if loc := r.Header.Get("Location"); loc != to {
		t.Fatalf("Location = %q, want %q", loc, to)
	}
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }

func loginForm(email, pw string) url.Values {
	return url.Values{"email": {email}, "password": {pw}}
}

func validRegister() url.Values {
	return url.Values{
		"name":                  {"Ada Lovelace"},
		"email":                 {"  Ada@Example.COM "},
		"password":              {"correct horse"},
		"password_confirmation": {"correct horse"},
	}
}

// registerAndDrain starts a workflows worker, registers Ada and runs the
// jobs until the onboarding workflow's verification mail is sent. The
// workflow then sleeps until the reminder; the test ends without waiting.
//
// Take any pool from tests.DB before calling it: a truncation registered
// after StartWorkflows runs before the worker shuts down.
func registerAndDrain(t *testing.T, c *tests.Client) {
	t.Helper()
	db := tests.DB(t)
	c.StartWorkflows()
	assertRedirect(t, c.PostForm("/register", validRegister()), "/dashboard")
	c.DrainJobs() // runs start_onboarding, which enqueues the workflow
	deadline := time.Now().Add(15 * time.Second)
	for {
		var n int
		if err := db.QueryRow(context.Background(),
			`SELECT count(*) FROM river_job WHERE kind = 'send_verification_email'`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n > 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("no send_verification_email job after 15s")
		}
		time.Sleep(20 * time.Millisecond)
	}
	c.DrainJobs()
}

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

// assertNotThrottled fails if r is the throttle's 429. Shared throttle tests
// use it for attempts inside the limit, whose answer depends on the UI.
func assertNotThrottled(t *testing.T, r *tests.Response) {
	t.Helper()
	if r.Code == http.StatusTooManyRequests {
		t.Fatalf("throttled inside the limit\n%s", r.Body)
	}
}

// resetRejectCase is a reset-password POST that must be refused: setup turns
// a fresh token and email for ada@example.com into the ones to post.
type resetRejectCase struct {
	name  string
	setup func(t *testing.T, token, email string) (string, string)
}

// resetRejectCases are the refused reset tokens. The shared test checks that
// each changes nothing; each UI's page test checks what the user sees.
var resetRejectCases = []resetRejectCase{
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

// postRejectedReset creates ada@example.com, requests a reset link, applies
// tc and posts the reset with the password "attacker pass".
func postRejectedReset(t *testing.T, tc resetRejectCase) *tests.Response {
	t.Helper()
	createUser(t, func(u *models.User) { u.Email = "ada@example.com" })
	c := tests.New(t)
	token, email := tokenOf(t, requestResetLink(t, c, "ada@example.com"))
	token, email = tc.setup(t, token, email)
	return c.PostForm("/reset-password", resetForm(token, email, "attacker pass"))
}
