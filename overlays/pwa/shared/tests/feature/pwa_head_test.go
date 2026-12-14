package feature_test

import (
	"testing"

	"app/tests"
)

// Both UIs put the PWA tags in the head of the login page.
func TestPWAHeadTags(t *testing.T) {
	c := tests.New(t)

	c.Get("/login").AssertOK().
		AssertSee(`rel="manifest" href="/manifest.webmanifest"`).
		AssertSee(`name="theme-color"`).
		AssertSee(`rel="apple-touch-icon" href="/pwa/apple-touch-icon.png"`)
}
