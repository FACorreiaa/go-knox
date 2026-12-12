package tests

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"strings"
)

// Inertia sends an Inertia visit, as the Inertia client does: X-Inertia:
// true, X-Requested-With, an HTML Accept header, the current asset version
// (services.UI.Version) and X-XSRF-TOKEN copied from the XSRF-TOKEN cookie
// when the jar holds one. A non-nil body is sent as JSON, the way Inertia 3's
// forms and router post.
//
// A version set on the client (WithHeader("X-Inertia-Version", "stale")) is
// kept. Sec-Fetch-Site comes from the client: same-origin unless it was built
// WithoutFetchMetadata.
func (c *Client) Inertia(method, path string, body any) *Response {
	c.t.Helper()
	h := http.Header{
		"X-Inertia":        {"true"},
		"X-Requested-With": {"XMLHttpRequest"},
		"Accept":           {"text/html, application/xhtml+xml"},
	}
	if c.headers.Get("X-Inertia-Version") == "" {
		h.Set("X-Inertia-Version", c.svc.UI.Version)
	}
	if tok := c.Cookie("XSRF-TOKEN"); tok != "" {
		h.Set("X-XSRF-TOKEN", tok)
	}
	var r io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			c.t.Fatalf("Inertia: %v", err)
		}
		r = bytes.NewReader(b)
		h.Set("Content-Type", "application/json")
	}
	return c.do(method, path, r, h)
}

// pageScript opens the page object in a full page load (gonertia's v3
// script-tag format, container "app").
const pageScript = `<script data-page="app" type="application/json">`

// InertiaPage returns the Inertia page object: the JSON body of an Inertia
// response (X-Inertia: true), or the JSON in the data-page script of a full
// page load. It fails the test if there is none. The page holds component,
// props, url, version and, when set, flash.
func (r *Response) InertiaPage() map[string]any {
	r.t.Helper()
	raw := r.Body
	if r.Header.Get("X-Inertia") != "true" {
		_, after, ok := strings.Cut(r.Body, pageScript)
		if !ok {
			r.t.Fatalf("%s: not an Inertia response (no X-Inertia header, no data-page script)\n%s", r.req, r.Body)
		}
		raw, _, ok = strings.Cut(after, "</script>")
		if !ok {
			r.t.Fatalf("%s: unterminated data-page script\n%s", r.req, r.Body)
		}
	}
	dec := json.NewDecoder(strings.NewReader(raw))
	var page map[string]any
	if err := dec.Decode(&page); err != nil {
		r.t.Fatalf("%s: page is not a JSON object: %v\n%s", r.req, err, raw)
	}
	if _, err := dec.Token(); err != io.EOF {
		r.t.Fatalf("%s: page JSON is followed by more data\n%s", r.req, raw)
	}
	return page
}

// AssertInertia checks that the response is an Inertia page (see InertiaPage)
// for component and returns its props.
func (r *Response) AssertInertia(component string) map[string]any {
	r.t.Helper()
	page := r.InertiaPage()
	if got, _ := page["component"].(string); got != component {
		r.t.Fatalf("%s: component %q, want %q\n%s", r.req, got, component, r.Body)
	}
	props, ok := page["props"].(map[string]any)
	if !ok {
		r.t.Fatalf("%s: page has no props object\n%s", r.req, r.Body)
	}
	return props
}
