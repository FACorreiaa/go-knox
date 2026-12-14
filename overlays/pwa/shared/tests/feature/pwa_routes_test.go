package feature_test

import (
	"encoding/json"
	"strings"
	"testing"

	"app/tests"
)

func TestPWARoutes(t *testing.T) {
	c := tests.New(t)

	res := c.Get("/manifest.webmanifest").AssertOK()
	var m map[string]any
	if err := json.Unmarshal([]byte(res.Body), &m); err != nil {
		t.Fatal(err)
	}
	if m["name"] != tests.AppName {
		t.Errorf("manifest name %v, want %q", m["name"], tests.AppName)
	}

	c.Get("/sw.js").AssertOK().AssertSee("goknox-pwa-")
	c.Get("/pwa/offline.html").AssertOK().AssertSee("You're offline")
	c.Get("/pwa/icon-192.png").AssertOK()
}

// The PWA files are stateless: they skip the session and CSRF middleware, so
// they set no cookie and do not vary on one. A service worker update check
// fetches /sw.js on every full page load. The client sends no
// Sec-Fetch-Site, so CSRF would set its cookie here if it ran.
func TestPWARoutesAreStateless(t *testing.T) {
	c := tests.New(t).WithoutFetchMetadata()
	for _, p := range []string{"/sw.js", "/manifest.webmanifest", "/pwa/offline.html", "/pwa/icon-192.png"} {
		res := c.Get(p).AssertOK()
		if got := res.Header.Values("Set-Cookie"); len(got) != 0 {
			t.Errorf("GET %s set cookies: %v", p, got)
		}
		if got := res.Header.Values("Vary"); strings.Contains(strings.Join(got, ","), "Cookie") {
			t.Errorf("GET %s ran the session middleware (Vary: %v)", p, got)
		}
	}
}
