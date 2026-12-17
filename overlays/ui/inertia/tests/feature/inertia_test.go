package feature_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/labstack/echo/v5"

	"app/internal/web"
	"app/services"
	"app/tests"
)

// testAssetVersion stands in for the build manifest, which tests run without
// (they run before `vp build`), so stale-version checks have a real version.
const testAssetVersion = "inertia-test-v1"

// inertiaClient builds a test client with a non-empty Inertia asset version
// and returns its services.
func inertiaClient(t *testing.T) (*tests.Client, *services.Services) {
	t.Helper()
	var s *services.Services
	c := tests.New(t, tests.WithServices(func(sv *services.Services) {
		services.WithInertiaVersion(testAssetVersion)(sv)
		s = sv
	}))
	if s.UI.Version == "" {
		t.Fatal("WithInertiaVersion left the version empty")
	}
	return c, s
}

// pageMW is the page middleware the routes apply (routes/pages.go), for
// throwaway test routes.
func pageMW(s *services.Services) []echo.MiddlewareFunc {
	return []echo.MiddlewareFunc{web.Inertia(s.UI.Inertia), web.ShareProps(s)}
}

// varyHas reports whether the Vary values in h name every one of want.
func varyHas(h http.Header, want ...string) bool {
	have := map[string]bool{}
	for _, v := range h.Values("Vary") {
		for f := range strings.SplitSeq(v, ",") {
			have[http.CanonicalHeaderKey(strings.TrimSpace(f))] = true
		}
	}
	for _, w := range want {
		if !have[http.CanonicalHeaderKey(w)] {
			return false
		}
	}
	return true
}

func TestInertiaStaleVersion409(t *testing.T) {
	c, s := inertiaClient(t)

	res := c.Inertia(http.MethodGet, "/login", nil).AssertOK()
	res.AssertInertia("Auth/Login")
	if v := res.InertiaPage()["version"]; v != s.UI.Version {
		t.Fatalf("page.version = %v, want %q", v, s.UI.Version)
	}

	stale := c.WithHeader("X-Inertia-Version", "stale")
	res = stale.Inertia(http.MethodGet, "/login", nil).AssertStatus(http.StatusConflict)
	if loc := res.Header.Get("X-Inertia-Location"); !strings.HasSuffix(loc, "/login") {
		t.Fatalf("X-Inertia-Location = %q, want it to end in /login", loc)
	}

	res = stale.Inertia(http.MethodPost, "/login", map[string]any{"email": "a@example.com", "password": "x"})
	if res.Code == http.StatusConflict {
		t.Fatalf("POST with a stale version got 409\n%s", res.Body)
	}
}

func TestInertiaErrorPages(t *testing.T) {
	c, _ := inertiaClient(t)

	// First, before any GET puts an XSRF-TOKEN cookie in the jar: no
	// fetch metadata and no token, so CSRF refuses it before any route runs.
	res := c.WithoutFetchMetadata().Inertia(http.MethodPost, "/login",
		map[string]any{"email": "a@example.com", "password": "x"}).AssertStatus(http.StatusForbidden)
	if res.Header.Get("X-Inertia") != "true" {
		t.Fatalf("CSRF 403: X-Inertia = %q, want true", res.Header.Get("X-Inertia"))
	}
	if p := res.AssertInertia("Error"); p["status"] != float64(http.StatusForbidden) {
		t.Fatalf("CSRF 403: props.status = %v", p["status"])
	}

	// An unmatched route never runs the page middleware (G11), so the
	// shared props are computed by the error page itself.
	res = c.Inertia(http.MethodGet, "/nope", nil).AssertStatus(http.StatusNotFound)
	if res.Header.Get("X-Inertia") != "true" {
		t.Fatalf("404: X-Inertia = %q, want true", res.Header.Get("X-Inertia"))
	}
	p := res.AssertInertia("Error")
	if p["status"] != float64(http.StatusNotFound) || p["message"] != "Not Found" {
		t.Fatalf("404 props: status %v, message %v", p["status"], p["message"])
	}
	auth, ok := p["auth"].(map[string]any)
	if !ok {
		t.Fatalf("404 props.auth missing: %v", p)
	}
	if u, ok := auth["user"]; !ok || u != nil {
		t.Fatalf("404 props.auth.user = %v (present %v), want null", u, ok)
	}
	if p["appName"] != tests.AppName {
		t.Fatalf("404 props.appName = %v", p["appName"])
	}
	if !varyHas(res.Header, "X-Inertia", "Cookie") {
		t.Fatalf("404 Vary = %q", res.Header.Values("Vary"))
	}

	// A full page load gets the same page in HTML.
	res = c.Get("/nope").AssertStatus(http.StatusNotFound).AssertSee("data-page")
	if ct := res.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/html") {
		t.Fatalf("full-page 404 content-type = %q", ct)
	}
	if p := res.AssertInertia("Error"); p["status"] != float64(http.StatusNotFound) {
		t.Fatalf("full-page 404 props.status = %v", p["status"])
	}
	res.AssertSee("<title inertia>" + tests.AppName + "</title>")
}

func TestInertiaHandlerErrorAndPanic(t *testing.T) {
	c, s := inertiaClient(t)
	c.Echo().GET("/test/teapot", func(*echo.Context) error {
		return echo.NewHTTPError(http.StatusTeapot, "teapot")
	}, pageMW(s)...)
	c.Echo().GET("/test/panic", func(*echo.Context) error { panic("boom") }, pageMW(s)...)

	for _, tc := range []struct {
		path   string
		status int
		msg    string
	}{
		{"/test/teapot", http.StatusTeapot, "teapot"},
		{"/test/panic", http.StatusInternalServerError, "Internal Server Error"},
	} {
		res := c.Inertia(http.MethodGet, tc.path, nil).AssertStatus(tc.status)
		if loc := res.Header.Get("Location"); loc != "" {
			t.Fatalf("%s: redirected to %q", tc.path, loc)
		}
		if res.Header.Get("X-Inertia") != "true" {
			t.Fatalf("%s: X-Inertia = %q, want true", tc.path, res.Header.Get("X-Inertia"))
		}
		// InertiaPage fails unless the body is exactly one JSON object.
		p := res.AssertInertia("Error")
		if p["status"] != float64(tc.status) || p["message"] != tc.msg {
			t.Fatalf("%s: props status %v, message %v", tc.path, p["status"], p["message"])
		}
		if _, ok := p["auth"]; !ok {
			t.Fatalf("%s: props.auth missing", tc.path)
		}
		if !varyHas(res.Header, "X-Inertia", "Cookie") {
			t.Fatalf("%s: Vary = %q", tc.path, res.Header.Values("Vary"))
		}

		// A full page load of the same route gets the HTML error page.
		html := c.Get(tc.path).AssertStatus(tc.status)
		if p := html.AssertInertia("Error"); p["status"] != float64(tc.status) {
			t.Fatalf("%s full page: props.status = %v", tc.path, p["status"])
		}
	}
}

func TestInertiaVaryCookie(t *testing.T) {
	c, s := inertiaClient(t)
	// The recorder snapshots headers when they are written, so this sees
	// what a client would, not later changes to the live header map.
	serve := func(h http.Header) *http.Response {
		req := httptest.NewRequest(http.MethodGet, "http://example.test/login", nil)
		req.Header = h
		rec := httptest.NewRecorder()
		c.Echo().ServeHTTP(rec, req)
		return rec.Result()
	}
	for name, h := range map[string]http.Header{
		"inertia":   {"X-Inertia": {"true"}, "X-Inertia-Version": {s.UI.Version}},
		"full page": {},
		"stale 409": {"X-Inertia": {"true"}, "X-Inertia-Version": {"stale"}},
	} {
		res := serve(h)
		if res.StatusCode >= 400 && res.StatusCode != http.StatusConflict {
			t.Fatalf("%s: status %d", name, res.StatusCode)
		}
		if !varyHas(res.Header, "X-Inertia", "Cookie") {
			t.Fatalf("%s: Vary = %q, want X-Inertia and Cookie", name, res.Header.Values("Vary"))
		}
	}
	if res := c.Inertia(http.MethodGet, "/login", nil).AssertOK(); !varyHas(res.Header, "X-Inertia", "Cookie") {
		t.Fatalf("Vary = %q", res.Header.Values("Vary"))
	}
}

// TestInertiaFlash checks that web.Flash, the flash every UI shares, shows as
// page.flash.<kind> on the next page, once, even across a redirect that does
// not go through gonertia (the auth middleware's c.Redirect).
func TestInertiaFlash(t *testing.T) {
	c, s := inertiaClient(t)
	c.Echo().POST("/test/flash", func(ec *echo.Context) error {
		web.Flash(ec, s.Sessions, "success", "Welcome!")
		return ec.Redirect(http.StatusSeeOther, "/test/bounce")
	}, pageMW(s)...)
	c.Echo().GET("/test/bounce", func(ec *echo.Context) error {
		return ec.Redirect(http.StatusFound, "/login")
	}, pageMW(s)...)

	c.Inertia(http.MethodPost, "/test/flash", map[string]any{}).AssertStatus(http.StatusSeeOther)
	c.Inertia(http.MethodGet, "/test/bounce", nil).AssertStatus(http.StatusFound)
	page := c.Inertia(http.MethodGet, "/login", nil).AssertOK().InertiaPage()
	flash, _ := page["flash"].(map[string]any)
	if flash["success"] != "Welcome!" {
		t.Fatalf("page.flash = %v, want success: Welcome!", page["flash"])
	}
	if f := c.Inertia(http.MethodGet, "/login", nil).AssertOK().InertiaPage()["flash"]; f != nil {
		t.Fatalf("flash shown twice: %v", f)
	}

	// The same with full page loads, where the redirect is written (and the
	// session committed) while the handler runs.
	c.PostForm("/test/flash", url.Values{}).AssertStatus(http.StatusSeeOther)
	c.Get("/test/bounce").AssertStatus(http.StatusFound)
	page = c.Get("/login").AssertOK().InertiaPage()
	flash, _ = page["flash"].(map[string]any)
	if flash["success"] != "Welcome!" {
		t.Fatalf("full page: page.flash = %v, want success: Welcome!", page["flash"])
	}
	if f := c.Get("/login").AssertOK().InertiaPage()["flash"]; f != nil {
		t.Fatalf("full page: flash shown twice: %v", f)
	}
}

// TestInertiaErrorsDoNotSurviveARedirect checks that validation errors reach
// only the next request: when that request redirects (the auth middleware's
// c.Redirect), they are dropped rather than shown on the page the redirect
// chain ends on, while a flash message still goes through (TestInertiaFlash).
func TestInertiaErrorsDoNotSurviveARedirect(t *testing.T) {
	c, s := inertiaClient(t)
	c.Echo().POST("/test/fail", func(ec *echo.Context) error {
		return web.BackOr(ec, s, map[string]string{"email": "The email is invalid."}, "/test/bounce")
	}, pageMW(s)...)
	c.Echo().GET("/test/bounce", func(ec *echo.Context) error {
		return ec.Redirect(http.StatusFound, "/login")
	}, pageMW(s)...)

	c.Inertia(http.MethodPost, "/test/fail", map[string]any{}).AssertStatus(http.StatusSeeOther)
	c.Inertia(http.MethodGet, "/test/bounce", nil).AssertStatus(http.StatusFound)
	p := c.Inertia(http.MethodGet, "/login", nil).AssertOK().AssertInertia("Auth/Login")
	if errs, _ := p["errors"].(map[string]any); len(errs) != 0 {
		t.Fatalf("props.errors = %v after a redirect, want none", p["errors"])
	}

	c.PostForm("/test/fail", url.Values{}).AssertStatus(http.StatusSeeOther)
	c.Get("/test/bounce").AssertStatus(http.StatusFound)
	p = c.Get("/login").AssertOK().AssertInertia("Auth/Login")
	if errs, _ := p["errors"].(map[string]any); len(errs) != 0 {
		t.Fatalf("full page: props.errors = %v after a redirect, want none", p["errors"])
	}
}

// TestInertiaBackWithErrors checks web.Back: a 303 to the Referer, with the
// validation errors in props.errors on the next page only.
func TestInertiaBackWithErrors(t *testing.T) {
	c, s := inertiaClient(t)
	c.Echo().POST("/test/back", func(ec *echo.Context) error {
		return web.Back(ec, s, map[string]string{"email": "The email is invalid."})
	}, pageMW(s)...)

	res := c.WithHeader("Referer", "http://example.test/login?x=1").
		Inertia(http.MethodPost, "/test/back", map[string]any{}).AssertStatus(http.StatusSeeOther)
	if loc := res.Header.Get("Location"); loc != "/login?x=1" {
		t.Fatalf("Location = %q, want /login?x=1", loc)
	}
	p := c.Inertia(http.MethodGet, "/login", nil).AssertOK().AssertInertia("Auth/Login")
	errs, _ := p["errors"].(map[string]any)
	if errs["email"] != "The email is invalid." {
		t.Fatalf("props.errors = %v", p["errors"])
	}
	p = c.Inertia(http.MethodGet, "/login", nil).AssertOK().AssertInertia("Auth/Login")
	if errs, _ := p["errors"].(map[string]any); len(errs) != 0 {
		t.Fatalf("errors shown twice: %v", p["errors"])
	}

	// No Referer, one from another site, or a same-host one whose path a
	// browser reads as another host (protocol-relative) goes back to /.
	for _, ref := range []string{
		"", "https://evil.example/login", "//evil.example/",
		"http://example.test//evil.example/", "http://example.test//evil.example",
	} {
		cl := c
		if ref != "" {
			cl = c.WithHeader("Referer", ref)
		}
		res := cl.Inertia(http.MethodPost, "/test/back", map[string]any{}).AssertStatus(http.StatusSeeOther)
		if loc := res.Header.Get("Location"); loc != "/" {
			t.Fatalf("Referer %q: Location = %q, want /", ref, loc)
		}
	}

	// Backslashes come back percent-encoded (RequestURI escapes them), and
	// encoded slashes stay encoded, so these resolve on this host. Whatever
	// Location comes back must.
	base, _ := url.Parse("http://example.test/test/back")
	for _, ref := range []string{
		`http://example.test/\evil.example`, `http://example.test/\/evil.example`,
		"http://example.test/%5Cevil.example", "http://example.test/%2F%2Fevil.example",
		"http://example.test/%2F/evil.example", `http://example.test/%5C\evil.example`,
		"http://example.test/./%2Fevil.example", "http://example.test/login?next=//evil.example",
	} {
		res := c.WithHeader("Referer", ref).
			Inertia(http.MethodPost, "/test/back", map[string]any{}).AssertStatus(http.StatusSeeOther)
		loc := res.Header.Get("Location")
		t.Logf("Referer %q: Location %q", ref, loc)
		to, err := base.Parse(loc)
		if err != nil || to.Host != "example.test" || strings.HasPrefix(loc, "//") || strings.HasPrefix(loc, `/\`) {
			t.Fatalf("Referer %q: Location %q resolves to %v (%v), off this host", ref, loc, to, err)
		}
	}
}

// TestInertiaBind checks web.Bind reads JSON and form bodies alike.
func TestInertiaBind(t *testing.T) {
	c, _ := inertiaClient(t)
	type in struct {
		Email    string `json:"email" form:"email"`
		Remember bool   `json:"remember" form:"remember"`
	}
	c.Echo().POST("/test/bind", func(ec *echo.Context) error {
		var v in
		if err := web.Bind(ec, &v); err != nil {
			return err
		}
		return ec.JSON(http.StatusOK, v)
	})

	var got in
	res := c.Inertia(http.MethodPost, "/test/bind", map[string]any{"email": "a@x.io", "remember": true}).AssertOK()
	if err := json.Unmarshal([]byte(res.Body), &got); err != nil || got != (in{"a@x.io", true}) {
		t.Fatalf("JSON bind: %+v (%v)", got, err)
	}
	got = in{}
	res = c.PostForm("/test/bind", url.Values{"email": {"b@x.io"}, "remember": {"true"}}).AssertOK()
	if err := json.Unmarshal([]byte(res.Body), &got); err != nil || got != (in{"b@x.io", true}) {
		t.Fatalf("form bind: %+v (%v)", got, err)
	}
}
