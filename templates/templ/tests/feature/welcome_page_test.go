// Tests of the Templ UI's welcome page and layout: markup, htmx and Alpine.
// Another UI deletes this file.
package feature_test

import (
	"encoding/json"
	"html"
	"net/url"
	"os"
	"regexp"
	"testing"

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

func TestPingWithFetchMetadata(t *testing.T) {
	c := tests.New(t)
	c.PostForm("/welcome/ping", url.Values{}).AssertOK().AssertSee(`<p id="pong">pong at `)
}

func TestWelcomeHasNoStream(t *testing.T) {
	c := tests.New(t)
	c.Get("/").AssertOK().AssertDontSee("data-stream").AssertDontSee(`x-data="notifications"`)
}

func TestLayoutNavShowsGuestLinksOrUser(t *testing.T) {
	c := authClient(t)
	c.Get("/").AssertOK().
		AssertSee(`href="/login"`).
		AssertSee(`href="/register"`).
		AssertDontSee(`action="/logout"`)

	u := createUser(t)
	tests.LoginAs(c, u, false)
	c.Get("/").AssertOK().
		AssertSee(u.Name).
		AssertSee(`action="/logout"`).
		AssertSee(`name="_csrf"`).
		AssertDontSee(`href="/register"`)
}
