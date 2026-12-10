// Flows that post the auth and welcome forms through the page handlers and
// check only what every UI shares: redirects, the text of flash messages,
// the database, mail and jobs. They post forms, which every UI's handlers
// bind. A UI's rendering of failures (a 422 page, or a redirect back with
// errors) is tested with its pages, in *_page_test.go.
package feature_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"github.com/riverqueue/river/riverdriver/riverpgxv5"
	"github.com/riverqueue/river/rivertest"

	"app/events"
	"app/internal/accounts"
	"app/internal/auth"
	ievents "app/internal/events"
	"app/jobs"
	"app/models"
	"app/tests"
	"app/workflows"
)

func TestLoginSuccessRedirectsToIntended(t *testing.T) {
	c := tests.New(t)
	u := createUser(t, verified)
	assertRedirect(t, c.Get("/dashboard"), "/login")
	c.Get("/login").AssertOK()
	assertRedirect(t, c.PostForm("/login", loginForm(u.Email, "password")), "/dashboard")
	c.Get("/dashboard").AssertOK().AssertSee(u.Name)
}

func TestLoginMixedCaseEmail(t *testing.T) {
	c := tests.New(t)
	u := createUser(t, func(u *models.User) { u.Email = "mixed@example.com" })
	_ = u
	assertRedirect(t, c.PostForm("/login", loginForm(" MiXed@Example.com ", "password")), "/dashboard")
}

func TestLoginRenewsSessionToken(t *testing.T) {
	c := tests.New(t)
	u := createUser(t)
	assertRedirect(t, c.Get("/dashboard"), "/login") // starts a session (remembers the URL)
	before := c.Cookie("session")
	if before == "" {
		t.Fatal("no session cookie before login")
	}
	assertRedirect(t, c.PostForm("/login", loginForm(u.Email, "password")), "/dashboard")
	if after := c.Cookie("session"); after == "" || after == before {
		t.Fatalf("session token not renewed: %q -> %q", before, after)
	}
}

func TestRegisterCreatesUserAndLogsIn(t *testing.T) {
	c := tests.New(t)
	assertRedirect(t, c.PostForm("/register", validRegister()), "/dashboard")
	// Logged in, but unverified: the dashboard sends the user to the notice,
	// which shows the welcome flash.
	assertRedirect(t, c.Get("/dashboard"), "/verify-email")
	c.Get("/verify-email").AssertOK().AssertSee(accounts.WelcomeStatus)

	u, err := models.FindUserByEmail(context.Background(), tests.DB(t), "ada@example.com")
	if err != nil {
		t.Fatal(err)
	}
	if err := models.MarkEmailVerified(context.Background(), tests.DB(t), u.ID); err != nil {
		t.Fatal(err)
	}
	c.Get("/dashboard").AssertOK().AssertSee("Ada Lovelace")
	if u.Email != "ada@example.com" {
		t.Fatalf("email stored as %q", u.Email)
	}
}

func TestRegisterQueuesOnboardingListener(t *testing.T) {
	c := tests.New(t)
	db := tests.DB(t)
	registerAndDrain(t, c)
	u, err := models.FindUserByEmail(context.Background(), db, "ada@example.com")
	if err != nil {
		t.Fatal(err)
	}
	job := rivertest.RequireInserted(context.Background(), t, riverpgxv5.New(db),
		&ievents.ListenerArgs{Name: "start_onboarding"}, nil)
	var ev events.UserRegistered // jsonb may reformat whitespace, so decode
	if err := json.Unmarshal(job.Args.Event, &ev); err != nil || ev.UserID != u.ID {
		t.Fatalf("event = %s (%v), want user_id %d", job.Args.Event, err, u.ID)
	}
	sent := c.Mail().Sent()
	if len(sent) != 1 || sent[0].To != "ada@example.com" {
		t.Fatalf("sent %+v, want one verification mail to ada@example.com", sent)
	}
}

// Without a worker the workflow is only enqueued: its row exists, by name.
func TestRegisterStartsOnboarding(t *testing.T) {
	c := tests.New(t)
	assertRedirect(t, c.PostForm("/register", validRegister()), "/dashboard")
	c.DrainJobs()
	u, err := models.FindUserByEmail(context.Background(), tests.DB(t), "ada@example.com")
	if err != nil {
		t.Fatal(err)
	}
	var name string
	if err := tests.DB(t).QueryRow(context.Background(),
		`SELECT name FROM dbos.workflow_status WHERE workflow_uuid = $1`, workflows.OnboardingID(u.ID)).Scan(&name); err != nil {
		t.Fatalf("onboarding workflow row: %v", err)
	}
	if name != "onboarding" {
		t.Fatalf("workflow name %q, want onboarding", name)
	}
}

var verifyLink = regexp.MustCompile(`https?://[^\s"<]+/verify-email/[^\s"<]+`)

// registerAndLink registers Ada, runs the jobs and the onboarding workflow
// until the verification mail is sent, and returns the path and query of the
// link in the mail.
func registerAndLink(t *testing.T, c *tests.Client) string {
	t.Helper()
	registerAndDrain(t, c)
	sent := c.Mail().Sent()
	if len(sent) != 1 {
		t.Fatalf("sent %d messages, want 1", len(sent))
	}
	raw := verifyLink.FindString(sent[0].Text)
	if raw == "" {
		t.Fatalf("no link in %q", sent[0].Text)
	}
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	return u.RequestURI()
}

func TestRegisterSendsVerificationMail(t *testing.T) {
	c := tests.New(t)
	registerAndDrain(t, c)
	sent := c.Mail().Sent()
	if len(sent) != 1 {
		t.Fatalf("sent %d messages, want 1", len(sent))
	}
	m := sent[0]
	if m.To != "ada@example.com" || m.Subject != "Verify your email address" {
		t.Fatalf("to=%q subject=%q", m.To, m.Subject)
	}
	for name, body := range map[string]string{"text": m.Text, "html": m.HTML} {
		if !strings.Contains(body, "/verify-email/") {
			t.Errorf("%s lacks a /verify-email/ link: %s", name, body)
		}
	}
}

func TestVerifyLinkMarksVerified(t *testing.T) {
	c := tests.New(t)
	db := tests.DB(t) // before registerAndLink; see registerAndDrain
	link := registerAndLink(t, c)
	assertRedirect(t, c.Get(link), "/dashboard")
	u, err := models.FindUserByEmail(context.Background(), db, "ada@example.com")
	if err != nil {
		t.Fatal(err)
	}
	if u.EmailVerifiedAt == nil {
		t.Fatal("email_verified_at is null")
	}
	c.Get("/dashboard").AssertOK().AssertSee("Email verified.")
	// A second visit is a harmless redirect.
	assertRedirect(t, c.Get(link), "/dashboard")
}

func TestVerifyLinkSurvivesLoginDetour(t *testing.T) {
	c := tests.New(t)
	db := tests.DB(t) // before registerAndLink; see registerAndDrain
	link := registerAndLink(t, c)
	assertRedirect(t, c.PostForm("/logout", url.Values{}), "/")
	assertRedirect(t, c.Get(link), "/login")
	assertRedirect(t, c.PostForm("/login", loginForm("ada@example.com", "correct horse")), link)
	assertRedirect(t, c.Get(link), "/dashboard")
	u, err := models.FindUserByEmail(context.Background(), db, "ada@example.com")
	if err != nil {
		t.Fatal(err)
	}
	if u.EmailVerifiedAt == nil {
		t.Fatal("not verified")
	}
}

const forgotFlash = "If that email is registered, we have sent a password reset link."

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

func TestResetPasswordFlow(t *testing.T) {
	c := tests.New(t)
	u := createUser(t, func(u *models.User) { u.Email = "ada@example.com" })
	link := requestResetLink(t, c, " Ada@Example.com ")
	c.Get(link).AssertOK()
	token, email := tokenOf(t, link)
	if email != "ada@example.com" {
		t.Fatalf("email in link = %q", email)
	}
	assertRedirect(t, c.PostForm("/reset-password", resetForm(token, email, "brand new pass")), "/login")
	c.Get("/login").AssertOK().AssertSee(accounts.ResetStatus)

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
			res := c.PostForm("/reset-password", resetForm(token, email, "attacker pass"))
			if res.Code == http.StatusSeeOther && res.Header.Get("Location") == "/login" {
				t.Fatal("a rejected token was redirected to /login as a success")
			}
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
	if loc := c.PostForm("/reset-password", resetForm(token, email, strings.Repeat("a", 73))).Header.Get("Location"); loc == "/login" {
		t.Fatal("a 73-byte password was accepted")
	}
	// Validation failed, so the token must still work.
	assertRedirect(t, c.PostForm("/reset-password", resetForm(token, email, strings.Repeat("a", 72))), "/login")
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

func TestFlashRoundTrip(t *testing.T) {
	c := tests.New(t)
	if res := c.PostForm("/welcome/ping", nil); res.Code >= 400 {
		t.Fatalf("ping: status %d", res.Code)
	}
	c.Get("/").AssertOK().AssertSee("Pinged")
	c.Get("/").AssertOK().AssertDontSee("Pinged")
}

func TestPingEnqueues(t *testing.T) {
	c := tests.New(t)
	if res := c.PostForm("/welcome/ping", nil); res.Code >= 400 {
		t.Fatalf("ping: status %d", res.Code)
	}
	rivertest.RequireInserted(context.Background(), t, riverpgxv5.New(tests.DB(t)), &jobs.ExampleArgs{}, nil)
}
