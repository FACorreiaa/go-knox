package feature_test

import (
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"sync"
	"testing"

	"app/models"
	"app/tests"
)

func loginForm(email, pw string) url.Values {
	return url.Values{"email": {email}, "password": {pw}}
}

var csrfValue = regexp.MustCompile(`name="_csrf" value="[^"]*"`)

func TestLoginSuccessRedirectsToIntended(t *testing.T) {
	c := tests.New(t)
	u := createUser(t, verified)
	assertRedirect(t, c.Get("/dashboard"), "/login")
	c.Get("/login").AssertOK().AssertSee("Log in")
	assertRedirect(t, c.PostForm("/login", loginForm(u.Email, "password")), "/dashboard")
	c.Get("/dashboard").AssertOK().AssertSee(u.Name)
}

func TestLoginMixedCaseEmail(t *testing.T) {
	c := tests.New(t)
	u := createUser(t, func(u *models.User) { u.Email = "mixed@example.com" })
	_ = u
	assertRedirect(t, c.PostForm("/login", loginForm(" MiXed@Example.com ", "password")), "/dashboard")
}

func TestLoginFailureSameForUnknownAndWrong(t *testing.T) {
	c := tests.New(t)
	u := createUser(t)
	a := c.PostForm("/login", loginForm(u.Email, "wrong password")).AssertStatus(422).
		AssertSee("These credentials do not match our records.")
	b := c.PostForm("/login", loginForm("nobody@example.com", "wrong password")).AssertStatus(422).
		AssertSee("These credentials do not match our records.")
	strip := func(s string) string { return csrfValue.ReplaceAllString(s, "") }
	// The old input differs by email only; normalise it.
	norm := func(s, email string) string {
		return regexp.MustCompile(regexp.QuoteMeta(email)).ReplaceAllString(strip(s), "EMAIL")
	}
	if norm(a.Body, u.Email) != norm(b.Body, "nobody@example.com") {
		t.Fatal("bodies differ between unknown email and wrong password")
	}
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

func TestLoginRateLimited(t *testing.T) {
	c := tests.New(t)
	for i := 0; i < 5; i++ {
		c.PostForm("/login", loginForm("x@example.com", "bad")).AssertStatus(422)
	}
	c.PostForm("/login", loginForm("X@example.com", "bad")).AssertStatus(429)
	// Another email from the same IP has its own bucket.
	c.PostForm("/login", loginForm("y@example.com", "bad")).AssertStatus(422)
}

func TestLoginRateLimitedPerIP(t *testing.T) {
	c := tests.New(t)
	// Each attempt runs bcrypt, and the 30/min bucket refills one slot every
	// 2s, so send the first 30 at once to stay well inside that window.
	var wg sync.WaitGroup
	codes := make(chan int, 30)
	for i := 0; i < 30; i++ {
		wg.Go(func() {
			codes <- c.PostForm("/login", loginForm(fmt.Sprintf("user%d@example.com", i), "bad")).Code
		})
	}
	wg.Wait()
	close(codes)
	for code := range codes {
		if code != http.StatusUnprocessableEntity {
			t.Fatalf("attempt within the IP limit: status %d, want 422", code)
		}
	}
	c.PostForm("/login", loginForm("user30@example.com", "bad")).AssertStatus(http.StatusTooManyRequests)
}

func TestLogout(t *testing.T) {
	c := tests.New(t)
	tests.LoginAs(c, createUser(t), false)
	assertRedirect(t, c.PostForm("/logout", url.Values{}), "/")
	assertRedirect(t, c.Get("/dashboard"), "/login")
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

	// The throttle counts the body's email, not the query's.
	for i := 0; i < 5; i++ {
		c.PostForm("/login?email=y@example.com", loginForm("x@example.com", "bad")).AssertStatus(422)
	}
	c.PostForm("/login", loginForm("x@example.com", "bad")).AssertStatus(429)
	c.PostForm("/login", loginForm("y@example.com", "bad")).AssertStatus(422)
}
