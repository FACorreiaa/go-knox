package feature_test

import (
	"net/url"
	"testing"

	"app/tests"
)

func TestGuestPagesRedirectUsers(t *testing.T) {
	c := tests.New(t)
	tests.LoginAs(c, createUser(t), false)
	assertRedirect(t, c.Get("/login"), "/dashboard")
	assertRedirect(t, c.Get("/register"), "/dashboard")
}

func TestRegisterRateLimited(t *testing.T) {
	c := tests.New(t)
	for i := 0; i < 10; i++ {
		assertNotThrottled(t, c.PostForm("/register", url.Values{}))
	}
	c.PostForm("/register", url.Values{}).AssertStatus(429)
}
