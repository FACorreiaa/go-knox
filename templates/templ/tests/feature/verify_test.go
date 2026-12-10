package feature_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/riverqueue/river/riverdriver/riverpgxv5"
	"github.com/riverqueue/river/rivertest"

	"app/internal/signed"
	"app/jobs"
	"app/models"
	"app/tests"
)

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

func emailHash(email string) string {
	sum := sha256.Sum256([]byte(strings.ToLower(email)))
	return hex.EncodeToString(sum[:])
}

func TestVerifyLinkRejects(t *testing.T) {
	sign := func(path string, exp time.Time) string {
		u := url.URL{Scheme: "http", Host: "example.test", Path: path}
		s := signed.New(tests.Config().Key).Sign(u, exp)
		pu, _ := url.Parse(s)
		return pu.RequestURI()
	}
	future := time.Now().Add(time.Hour)
	cases := []struct {
		name string
		link func(t *testing.T, u *models.User) string
	}{
		{"tampered signature", func(t *testing.T, u *models.User) string {
			l := sign("/verify-email/"+itoa(u.ID)+"/"+jobs.EmailHash(u.Email), future)
			last := "a"
			if strings.HasSuffix(l, "a") {
				last = "b"
			}
			return l[:len(l)-1] + last
		}},
		{"expired", func(t *testing.T, u *models.User) string {
			return sign("/verify-email/"+itoa(u.ID)+"/"+jobs.EmailHash(u.Email), time.Now().Add(-time.Minute))
		}},
		{"other user's id", func(t *testing.T, u *models.User) string {
			return sign("/verify-email/"+itoa(u.ID+1000)+"/"+jobs.EmailHash(u.Email), future)
		}},
		{"email changed after signing", func(t *testing.T, u *models.User) string {
			l := sign("/verify-email/"+itoa(u.ID)+"/"+jobs.EmailHash(u.Email), future)
			if _, err := tests.DB(t).Exec(context.Background(), `UPDATE users SET email = 'changed@example.com' WHERE id = $1`, u.ID); err != nil {
				t.Fatal(err)
			}
			return l
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := tests.New(t)
			u := createUser(t)
			tests.LoginAs(c, u, false)
			c.Get(tc.link(t, u)).AssertStatus(403)
			got, err := models.FindUser(context.Background(), tests.DB(t), u.ID)
			if err != nil {
				t.Fatal(err)
			}
			if got.EmailVerifiedAt != nil {
				t.Fatal("user was verified")
			}
		})
	}
}

func TestVerifyLinkInvalidMessage(t *testing.T) {
	c := tests.New(t)
	u := createUser(t)
	tests.LoginAs(c, u, false)
	c.Get("/verify-email/" + itoa(u.ID) + "/" + jobs.EmailHash(u.Email) + "?expires=1&signature=00").
		AssertStatus(403).AssertSee("Invalid or expired verification link.")
}

func TestDashboardRequiresVerified(t *testing.T) {
	c := tests.New(t)
	tests.LoginAs(c, createUser(t), false)
	assertRedirect(t, c.Get("/dashboard"), "/verify-email")
	c.Get("/verify-email").AssertOK().AssertSee("Resend verification email")
}

func TestVerifyNoticeRedirectsVerifiedUser(t *testing.T) {
	c := tests.New(t)
	tests.LoginAs(c, createUser(t, verified), false)
	c.Get("/dashboard").AssertOK()
	assertRedirect(t, c.PostForm("/email/verification-notification", url.Values{}), "/dashboard")
}

func TestResendEnqueuesAndThrottles(t *testing.T) {
	c := tests.New(t)
	u := createUser(t)
	tests.LoginAs(c, u, false)
	for i := 0; i < 6; i++ {
		assertRedirect(t, c.PostForm("/email/verification-notification", url.Values{}), "/verify-email")
	}
	c.Get("/verify-email").AssertOK().AssertSee("A new verification link has been sent.")
	rivertest.RequireManyInserted(context.Background(), t, riverpgxv5.New(tests.DB(t)),
		[]rivertest.ExpectedJob{{Args: &jobs.SendVerificationEmailArgs{UserID: u.ID}}, {Args: &jobs.SendVerificationEmailArgs{UserID: u.ID}}, {Args: &jobs.SendVerificationEmailArgs{UserID: u.ID}}, {Args: &jobs.SendVerificationEmailArgs{UserID: u.ID}}, {Args: &jobs.SendVerificationEmailArgs{UserID: u.ID}}, {Args: &jobs.SendVerificationEmailArgs{UserID: u.ID}}})
	c.PostForm("/email/verification-notification", url.Values{}).AssertStatus(429)
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }
