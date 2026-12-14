// The --ssr overlay's file: server-side rendering through the Node SSR
// server (build/ssr/ssr.js). See docs/ssr.md.
package services

import (
	"net/http"
	"strings"
	"time"

	"github.com/romsar/gonertia/v3"
)

// ssrOptions returns the gonertia options that turn on server-side
// rendering, or none when INERTIA_SSR_URL is empty. buildUI appends them to
// its own.
//
// gonertia posts each full page load's page object to <url>/render. On any
// failure (refused, timeout, a status of 400 or more, a body that is not
// JSON) it logs "ssr rendering error" and renders on the client, so the page
// still loads. Its default client has no timeout, which would let a hung SSR
// server hang every full page load: hence the client here.
//
// gonertia appends /render to the URL as given, so a trailing slash is
// dropped: //render would get Inertia's 200 "not found" answer, which
// decodes cleanly and renders a blank page.
func ssrOptions(s *Services) []gonertia.Option {
	ui := s.Config.UI
	if ui.SSRURL == "" {
		return nil
	}
	return []gonertia.Option{
		gonertia.WithSSR(strings.TrimSuffix(ui.SSRURL, "/")),
		gonertia.WithSSRHTTPClient(&http.Client{Timeout: ui.SSRTimeout}),
	}
}

// WithSSR returns a function that turns server-side rendering on, through
// the server at url with the given timeout, and rebuilds s.UI (with no asset
// version, like a run before `vp build`). Tests use it with a stub server.
// Apply it before the server is built:
//
//	tests.New(t, tests.WithServices(services.WithSSR(stub.URL, time.Second)))
func WithSSR(url string, timeout time.Duration) func(*Services) {
	return func(s *Services) {
		s.Config.UI.SSRURL = url
		s.Config.UI.SSRTimeout = timeout
		s.UI = buildUI(s, nil)
	}
}
