// The --ssr overlay's file: the Inertia server-side rendering settings. See
// docs/ssr.md.
package config

import (
	"fmt"
	"net/url"
	"time"
)

// UI holds the settings a UI overlay adds to Config. Env parses it as a
// nested struct, so its fields carry their own env tags.
type UI struct {
	// SSRURL is the Inertia SSR server, scheme://host[:port] only, e.g.
	// http://ssr:13714. Empty turns server-side rendering off: every page
	// renders on the client.
	SSRURL string `env:"INERTIA_SSR_URL"`
	// SSRTimeout bounds one render request. When the server is down, slow
	// or broken, the page renders on the client instead.
	SSRTimeout time.Duration `env:"INERTIA_SSR_TIMEOUT" envDefault:"2s"`
}

// validate checks the UI settings. Load calls it before returning.
func (u UI) validate() error {
	if u.SSRTimeout <= 0 {
		return fmt.Errorf("INERTIA_SSR_TIMEOUT must be positive, got %s", u.SSRTimeout)
	}
	if u.SSRURL == "" {
		return nil
	}
	// gonertia posts to the URL plus /render, and Inertia's server answers
	// any other path with a 200 and no page (a blank page, not a fallback),
	// so the URL may carry no path beyond "/", no query and no fragment.
	p, err := url.Parse(u.SSRURL)
	if err != nil || (p.Scheme != "http" && p.Scheme != "https") || p.Host == "" ||
		(p.Path != "" && p.Path != "/") || p.RawQuery != "" || p.Fragment != "" || p.ForceQuery {
		return fmt.Errorf("INERTIA_SSR_URL must be an http or https URL with no path, such as http://ssr:13714, got %q", u.SSRURL)
	}
	return nil
}
