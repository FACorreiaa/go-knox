package feature_test

import (
	"net/http"
	"testing"
)

// The PWA routes are outside the page middleware. Inertia pops the pending
// flash in that middleware, so fetching /sw.js must leave the flash alone.
func TestInertiaServiceWorkerKeepsFlash(t *testing.T) {
	c, _ := inertiaClient(t)
	assertRedirect(t, from(c, "/").Inertia(http.MethodPost, "/welcome/ping", map[string]any{}), "/")

	c.Get("/sw.js").AssertOK()

	page := c.Inertia(http.MethodGet, "/", nil).AssertOK().InertiaPage()
	if got := pageFlash(page)["success"]; got != "Pinged" {
		t.Fatalf("flash.success = %v, want Pinged (sw.js consumed it)", got)
	}
}
