package feature_test

import (
	"fmt"
	"net/http"
	"net/url"
	"testing"
	"time"

	"app/tests"
)

func TestLoginRateLimited(t *testing.T) {
	c := tests.New(t)
	for i := 0; i < 5; i++ {
		assertNotThrottled(t, c.PostForm("/login", loginForm("x@example.com", "bad")))
	}
	c.PostForm("/login", loginForm("X@example.com", "bad")).AssertStatus(429)
	// Another email from the same IP has its own bucket.
	assertNotThrottled(t, c.PostForm("/login", loginForm("y@example.com", "bad")))
}

func TestLoginRateLimitedPerIP(t *testing.T) {
	c := tests.New(t)
	for i := 0; i < 30; i++ {
		assertNotThrottled(t, c.PostForm("/login", loginForm(fmt.Sprintf("user%d@example.com", i), "bad")))
	}
	c.PostForm("/login", loginForm("user30@example.com", "bad")).AssertStatus(http.StatusTooManyRequests)
}

// The throttle refills over its window, on the clock tests control.
func TestLoginThrottleRefills(t *testing.T) {
	c := tests.New(t)
	for i := 0; i < 5; i++ {
		assertNotThrottled(t, c.PostForm("/login", loginForm("x@example.com", "bad")))
	}
	c.PostForm("/login", loginForm("x@example.com", "bad")).AssertStatus(http.StatusTooManyRequests)
	c.Advance(12 * time.Second) // 5 a minute: one slot back every 12s
	assertNotThrottled(t, c.PostForm("/login", loginForm("x@example.com", "bad")))
	c.PostForm("/login", loginForm("x@example.com", "bad")).AssertStatus(http.StatusTooManyRequests)
}

func TestLogout(t *testing.T) {
	c := tests.New(t)
	tests.LoginAs(c, createUser(t), false)
	assertRedirect(t, c.PostForm("/logout", url.Values{}), "/")
	assertRedirect(t, c.Get("/dashboard"), "/login")
}

// The login throttle keys on the body's email, never the URL query's, so the
// handler and the per-email key always agree.
func TestLoginThrottleKeysTheBodyEmail(t *testing.T) {
	c := tests.New(t)
	for i := 0; i < 5; i++ {
		assertNotThrottled(t, c.PostForm("/login?email=y@example.com", loginForm("x@example.com", "bad")))
	}
	c.PostForm("/login", loginForm("x@example.com", "bad")).AssertStatus(429)
	assertNotThrottled(t, c.PostForm("/login", loginForm("y@example.com", "bad")))
}

// Credentials in the URL query never log anyone in, whatever the body.
func TestLoginIgnoresQueryCredentials(t *testing.T) {
	c := tests.New(t)
	u := createUser(t, verified)
	q := "/login?" + url.Values{"email": {u.Email}, "password": {"password"}}.Encode()
	c.PostForm(q, loginForm("other@example.com", "bad"))
	c.PostForm(q, url.Values{})
	c.PostJSON(q, map[string]string{"email": "random@example.com"})
	assertRedirect(t, c.Get("/dashboard"), "/login")
}
