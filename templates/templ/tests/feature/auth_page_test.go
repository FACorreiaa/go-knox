// Tests of the Templ UI's auth pages: their markup and the 422 page a
// failed form gets. Another UI deletes this file.
package feature_test

import (
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"app/internal/accounts"
	"app/models"
	"app/tests"
)

var csrfValue = regexp.MustCompile(`name="_csrf" value="[^"]*"`)

func TestLoginFailureSameForUnknownAndWrong(t *testing.T) {
	c := tests.New(t)
	u := createUser(t)
	a := c.PostForm("/login", loginForm(u.Email, "wrong password")).AssertStatus(422).
		AssertSee(accounts.FailedLogin)
	b := c.PostForm("/login", loginForm("nobody@example.com", "wrong password")).AssertStatus(422).
		AssertSee(accounts.FailedLogin)
	strip := func(s string) string { return csrfValue.ReplaceAllString(s, "") }
	// The old input differs by email only; normalise it.
	norm := func(s, email string) string {
		return regexp.MustCompile(regexp.QuoteMeta(email)).ReplaceAllString(strip(s), "EMAIL")
	}
	if norm(a.Body, u.Email) != norm(b.Body, "nobody@example.com") {
		t.Fatal("bodies differ between unknown email and wrong password")
	}
}

// The login form is read from the body only, never from the URL query, so
// the handler and the per-email throttle key always agree.
func TestLoginReadsTheBodyNotTheQuery(t *testing.T) {
	c := tests.New(t)
	u := createUser(t, verified)
	q := "/login?" + url.Values{"email": {u.Email}, "password": {"password"}}.Encode()

	// A different email in the body wins over ?email=.
	c.PostForm(q, loginForm("other@example.com", "bad")).AssertStatus(422).
		AssertSee("other@example.com").AssertDontSee(u.Email)
	// No credentials in the body: the query's are ignored.
	c.PostForm(q, url.Values{}).AssertStatus(422)
	// A JSON body (which the Templ form never sends) does not let the
	// query's credentials through either, while the key reads the body.
	if res := c.PostJSON(q, map[string]string{"email": "random@example.com"}); res.Code != 422 {
		t.Fatalf("JSON body with credentials in the query: status %d, want 422", res.Code)
	}
}

func TestRegisterValidation(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(v url.Values)
		want   string
	}{
		{"missing name", func(v url.Values) { v.Set("name", "") }, "The name field is required."},
		{"bad email", func(v url.Values) { v.Set("email", "nope") }, "The email must be a valid email address."},
		{"no domain", func(v url.Values) { v.Set("email", "a@") }, "The email must be a valid email address."},
		{"no local part", func(v url.Values) { v.Set("email", "@b") }, "The email must be a valid email address."},
		{"display name", func(v url.Values) { v.Set("email", "Name <a@b.c>") }, "The email must be a valid email address."},
		{"two ats", func(v url.Values) { v.Set("email", "a@b@c.d") }, "The email must be a valid email address."},
		{"short password", func(v url.Values) { v.Set("password", "short"); v.Set("password_confirmation", "short") }, "The password must be at least 8 characters."},
		{"mismatch", func(v url.Values) { v.Set("password_confirmation", "different one") }, "The password confirmation does not match."},
		{"73 bytes", func(v url.Values) {
			p := strings.Repeat("a", 73)
			v.Set("password", p)
			v.Set("password_confirmation", p)
		}, "The password must not be greater than 72 bytes."},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := tests.New(t)
			v := validRegister()
			tc.mutate(v)
			r := c.PostForm("/register", v).AssertStatus(422).AssertSee(tc.want).AssertDontSee(v.Get("password"))
			if v.Get("name") != "" {
				r.AssertSee("Ada Lovelace")
			}
		})
	}
}

func TestRegisterDuplicateEmailAnyCase(t *testing.T) {
	c := tests.New(t)
	createUser(t, func(u *models.User) { u.Email = "foo@example.com" })
	v := validRegister()
	v.Set("email", "Foo@Example.COM")
	c.PostForm("/register", v).AssertStatus(422).AssertSee("has already been taken")
}

func TestForgotPasswordInvalidEmail(t *testing.T) {
	c := tests.New(t)
	forgot(c, "not-an-email").AssertStatus(422)
	forgot(c, "").AssertStatus(422)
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

func TestForgotPasswordRejectsInvalidEmail(t *testing.T) {
	c := tests.New(t)
	for _, email := range []string{"a@", "@b", "Name <a@b.c>"} {
		forgot(c, email).AssertStatus(http.StatusUnprocessableEntity).
			AssertSee("The email must be a valid email address.")
	}
}

// The forgot-password form is read from the body only: an ?email= in the URL
// is ignored, matching the per-email throttle key.
func TestForgotPasswordReadsTheBodyNotTheQuery(t *testing.T) {
	c := tests.New(t)
	u := createUser(t, verified)
	c.PostForm("/forgot-password?email="+url.QueryEscape(u.Email), url.Values{}).
		AssertStatus(http.StatusUnprocessableEntity)
}

func TestLoginPageRenders(t *testing.T) {
	c := tests.New(t)
	c.Get("/login").AssertOK().AssertSee("Log in")
}

func TestResetPasswordPageRenders(t *testing.T) {
	createUser(t, func(u *models.User) { u.Email = "ada@example.com" })
	c := tests.New(t)
	c.Get(requestResetLink(t, c, "ada@example.com")).AssertOK().AssertSee("Reset password")
}

// A refused token (reused, wrong email, expired or garbage) or a too-long
// password re-renders the form with a 422.
func TestResetPasswordRejectedPage(t *testing.T) {
	for _, tc := range resetRejectCases {
		t.Run(tc.name, func(t *testing.T) {
			postRejectedReset(t, tc).AssertStatus(422).AssertSee("This password reset token is invalid.")
		})
	}

	t.Run("too long", func(t *testing.T) {
		createUser(t, func(u *models.User) { u.Email = "ada@example.com" })
		c := tests.New(t)
		token, email := tokenOf(t, requestResetLink(t, c, "ada@example.com"))
		c.PostForm("/reset-password", resetForm(token, email, strings.Repeat("a", 73))).AssertStatus(422)
	})
}

func TestVerifyNoticePageRenders(t *testing.T) {
	c := tests.New(t)
	tests.LoginAs(c, createUser(t), false)
	c.Get("/verify-email").AssertOK().AssertSee("Resend verification email")
}

// The login page links the favicon. (That a plain app links no manifest is
// checked by the generator test and scripts/e2e.sh: --pwa adds one.)
func TestLoginPageLinksFavicon(t *testing.T) {
	c := tests.New(t)
	c.Get("/login").AssertOK().AssertSee(`<link rel="icon" href="/favicon.ico"`)
}
