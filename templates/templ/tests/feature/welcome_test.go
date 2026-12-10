package feature_test

import (
	"bytes"
	"context"
	"encoding/json"
	"html"
	"io/fs"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/riverqueue/river/riverdriver/riverpgxv5"
	"github.com/riverqueue/river/rivertest"

	"app/internal/vite"
	"app/jobs"
	"app/public"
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

	// The embedded build only exists after `npm run build`.
	if _, err := os.Stat("../../public/build/manifest.json"); err == nil {
		c.Get("/").AssertOK().AssertSee("/build/assets/")
	}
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
	token := c.Cookie("XSRF-TOKEN")
	if token == "" {
		t.Fatal("no XSRF-TOKEN cookie after GET /")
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

// The token htmx sends (hx-headers on <body>) is the one in the XSRF-TOKEN cookie,
// and posting it back works for a client without Fetch Metadata.
func TestCSRFTokenFromRenderedPage(t *testing.T) {
	c := tests.New(t).WithoutFetchMetadata()
	body := c.Get("/").AssertOK().Body

	m := regexp.MustCompile(`hx-headers="([^"]*)"`).FindStringSubmatch(body)
	if m == nil {
		t.Fatalf("no hx-headers attribute in page:\n%s", body)
	}
	var headers map[string]string
	if err := json.Unmarshal([]byte(html.UnescapeString(m[1])), &headers); err != nil {
		t.Fatalf("hx-headers %q: %v", m[1], err)
	}
	token := headers["X-CSRF-Token"]
	if token == "" {
		t.Fatalf("hx-headers has no X-CSRF-Token: %v", headers)
	}
	if cookie := c.Cookie("XSRF-TOKEN"); token != cookie {
		t.Fatalf("rendered token %q != XSRF-TOKEN cookie %q", token, cookie)
	}
	c.WithHeader("X-CSRF-Token", token).
		PostForm("/welcome/ping", nil).
		AssertOK().
		AssertSee(`id="pong"`)
}

// Without Fetch Metadata, a script (axios, Inertia) reads the XSRF-TOKEN
// cookie and sends it back as X-XSRF-TOKEN: a double-submit token.
func TestCSRFXSRFCookieFallback(t *testing.T) {
	c := tests.New(t).WithoutFetchMetadata()
	cookies := c.Get("/login").AssertOK().Cookies("XSRF-TOKEN")
	if len(cookies) != 1 {
		t.Fatalf("GET /login set %d XSRF-TOKEN cookies, want 1", len(cookies))
	}
	if cookies[0].HttpOnly {
		t.Error("XSRF-TOKEN cookie is HttpOnly; scripts must be able to read it")
	}
	token := cookies[0].Value
	if token == "" {
		t.Fatal("XSRF-TOKEN cookie is empty")
	}
	form := loginForm("nobody@example.com", "wrong password")
	if res := c.WithHeader("X-XSRF-TOKEN", token).PostForm("/login", form); res.Code == http.StatusForbidden {
		t.Fatalf("POST /login with X-XSRF-TOKEN: 403\n%s", res.Body)
	}
	c.PostForm("/login", form).AssertStatus(http.StatusForbidden)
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
	c.Get("/favicon.ico").AssertOK()

	// Whatever the build holds (a Vite build may replace .gitkeep), it is
	// served under /build/ and nowhere else.
	entries, err := fs.ReadDir(public.Build, ".")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.Type().IsRegular() {
			c.Get("/build/" + e.Name()).AssertOK()
			c.Get("/" + e.Name()).AssertStatus(http.StatusNotFound)
			return
		}
	}
	t.Skip("public/build has no files")
}

// Health checks and assets skip sessions and CSRF: no cookies are set.
func TestStatelessRoutesSetNoCookies(t *testing.T) {
	c := tests.New(t).WithoutFetchMetadata()
	for _, p := range []string{"/up", "/favicon.ico"} {
		if sc := c.Get(p).AssertOK().Header.Values("Set-Cookie"); len(sc) != 0 {
			t.Errorf("%s set cookies: %v", p, sc)
		}
	}
	if sc := c.Get("/").AssertOK().Header.Values("Set-Cookie"); len(sc) == 0 {
		t.Error("GET / set no cookies; expected the XSRF-TOKEN cookie")
	}
}

func TestPingEnqueues(t *testing.T) {
	c := tests.New(t)
	c.PostForm("/welcome/ping", nil).AssertOK()
	rivertest.RequireInserted(context.Background(), t, riverpgxv5.New(tests.DB(t)), &jobs.ExampleArgs{}, nil)
}
