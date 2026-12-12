// Inertia tests of the welcome page and its ping.
package feature_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/riverqueue/river/riverdriver/riverpgxv5"
	"github.com/riverqueue/river/rivertest"

	"app/jobs"
	"app/tests"
)

func TestInertiaWelcome(t *testing.T) {
	c, _ := inertiaClient(t)
	c.Inertia(http.MethodGet, "/", nil).AssertOK().AssertInertia("Welcome")
	c.Get("/").AssertOK().AssertInertia("Welcome")
}

func TestInertiaPing(t *testing.T) {
	c, _ := inertiaClient(t)
	res := from(c, "/").Inertia(http.MethodPost, "/welcome/ping", map[string]any{})
	assertRedirect(t, res, "/")
	rivertest.RequireInserted(context.Background(), t, riverpgxv5.New(tests.DB(t)), &jobs.ExampleArgs{}, nil)

	page := c.Inertia(http.MethodGet, "/", nil).AssertOK().InertiaPage()
	if got := pageFlash(page)["success"]; got != "Pinged" {
		t.Fatalf("flash.success = %v, want Pinged", got)
	}
	if f := c.Inertia(http.MethodGet, "/", nil).AssertOK().InertiaPage()["flash"]; f != nil {
		t.Fatalf("flash shown twice: %v", f)
	}
}
