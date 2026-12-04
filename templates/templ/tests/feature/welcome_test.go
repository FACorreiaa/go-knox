package feature_test

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"testing/fstest"

	"app/internal/vite"
	"app/services"
	"app/tests"
)

func TestWelcomeRenders(t *testing.T) {
	c := tests.New(t)
	c.Get("/").
		AssertOK().
		AssertSee(tests.AppName).
		AssertSee(`hx-post="/welcome/ping"`).
		AssertSee(`bg-indigo-600`).
		AssertSee(`x-data="{ open: false }"`)
}

// Review Focus 4: no manifest and no hot file still renders, omits the asset
// tags and logs a single warning.
func TestWelcomeRendersWithoutAssets(t *testing.T) {
	var logs bytes.Buffer
	log := slog.New(slog.NewTextHandler(&logs, nil))
	c := tests.New(t, tests.WithServices(func(s *services.Services) {
		s.Vite = vite.New("", fstest.MapFS{}, log)
	}))

	for range 2 {
		c.Get("/").AssertOK().AssertDontSee(`<script type="module"`).AssertSee(tests.AppName)
	}
	if n := strings.Count(logs.String(), "vite: no manifest"); n != 1 {
		t.Fatalf("want 1 warning, got %d:\n%s", n, logs.String())
	}
}

func TestUp(t *testing.T) {
	c := tests.New(t)
	r := c.Get("/up").AssertOK()
	if got := strings.TrimSpace(r.Body); got != "ok" {
		t.Fatalf("body = %q, want ok", got)
	}
}

func TestPingRequiresCSRF(t *testing.T) {
	c := tests.New(t).WithoutFetchMetadata()

	c.PostForm("/welcome/ping", nil).AssertStatus(http.StatusForbidden)

	c.Get("/").AssertOK()
	token := c.Cookie("_csrf")
	if token == "" {
		t.Fatal("no _csrf cookie after GET /")
	}
	c.WithHeader("X-CSRF-Token", token).
		PostForm("/welcome/ping", nil).
		AssertOK().
		AssertSee(`id="pong"`)

	// A wrong token is still refused.
	c.WithHeader("X-CSRF-Token", "nope").
		PostForm("/welcome/ping", nil).
		AssertStatus(http.StatusForbidden)
}

func TestPingWithFetchMetadata(t *testing.T) {
	c := tests.New(t)
	c.PostForm("/welcome/ping", url.Values{}).AssertOK().AssertSee(`<p id="pong">pong at `)
}

func TestCrossSitePostRefused(t *testing.T) {
	c := tests.New(t).WithHeader("Sec-Fetch-Site", "cross-site")
	c.PostForm("/welcome/ping", nil).AssertStatus(http.StatusForbidden)
}

func TestFlashRoundTrip(t *testing.T) {
	c := tests.New(t)
	c.PostForm("/welcome/ping", nil).AssertOK()
	c.Get("/").AssertOK().AssertSee("Pinged")
	c.Get("/").AssertOK().AssertDontSee("Pinged")
}

func TestBuildNotShadowing(t *testing.T) {
	c := tests.New(t)
	r := c.Get("/build/../up")
	if r.Code == http.StatusOK && strings.TrimSpace(r.Body) == "ok" {
		t.Fatalf("/build/../up reached the health route: %d %q", r.Code, r.Body)
	}
	r.AssertStatus(http.StatusNotFound)

	c.Get("/build/%2e%2e/up").AssertStatus(http.StatusNotFound)
	c.Get("/build/../../go.mod").AssertStatus(http.StatusNotFound)

	up := c.Get("/up").AssertOK()
	if strings.TrimSpace(up.Body) != "ok" {
		t.Fatalf("/up body = %q", up.Body)
	}
	c.Get("/").AssertOK()
}

func TestAssetsOnlyUnderBuild(t *testing.T) {
	c := tests.New(t)
	c.Get("/manifest.json").AssertStatus(http.StatusNotFound)
	c.Get("/build/.gitkeep").AssertStatus(http.StatusOK)
	c.Get("/favicon.ico").AssertOK()
}
