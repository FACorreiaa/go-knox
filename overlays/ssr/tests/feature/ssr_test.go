package feature_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"app/services"
	"app/tests"
)

// Every test here is a full page load of /login against a stub SSR server:
// never a real Node process, never the network.

// clientContainer is what gonertia renders when SSR fails: the page script
// and the empty mount point the client renders into.
const (
	clientScript    = `<script data-page="app"`
	clientContainer = `<div id="app"></div>`
)

// ssrStub starts an httptest server that routes like Inertia's SSR server:
// h runs only for a request path of exactly /render (no cleaning, so
// //render misses), and any other path gets a 200 {"status":"NOT_FOUND"}.
// It is closed when the test ends.
func ssrStub(t *testing.T, h http.HandlerFunc) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/render" {
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"status":"NOT_FOUND"}`)
			return
		}
		h(w, r)
	}))
	t.Cleanup(srv.Close)
	return srv
}

// renderLogin answers like a working SSR server.
func renderLogin(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	_, _ = io.WriteString(w, `{"head":["<meta name=\"ssr\" content=\"1\">"],"body":"<div data-server-rendered=\"true\" id=\"app\">SSR</div>"}`)
}

// ssrClient builds a test client that renders through the SSR server at url.
func ssrClient(t *testing.T, url string, timeout time.Duration) *tests.Client {
	t.Helper()
	return tests.New(t, tests.WithServices(services.WithSSR(url, timeout)))
}

func TestSSRRendersFromServer(t *testing.T) {
	const (
		head = `<meta name="ssr" content="1">`
		body = `<div data-server-rendered="true" id="app">SSR</div>`
	)
	srv := ssrStub(t, renderLogin)
	ssrClient(t, srv.URL, 2*time.Second).Get("/login").AssertOK().
		AssertSee(head).
		AssertSee(body).
		AssertDontSee(clientContainer)
}

// gonertia appends /render to the URL as given, so a trailing slash would
// post to //render, which Inertia's server answers with a 200 and no body:
// a blank page, not a fallback. ssrOptions drops the slash.
func TestSSRURLWithTrailingSlash(t *testing.T) {
	srv := ssrStub(t, renderLogin)
	ssrClient(t, srv.URL+"/", 2*time.Second).Get("/login").AssertOK().
		AssertSee(`<div data-server-rendered="true" id="app">SSR</div>`)
}

func TestSSRDownFallsBackToClient(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	url := srv.URL
	srv.Close() // nothing listens there any more: connection refused
	ssrClient(t, url, 2*time.Second).Get("/login").AssertOK().
		AssertSee(clientScript).
		AssertSee(clientContainer)
}

func TestSSRErrorFallsBackToClient(t *testing.T) {
	for name, h := range map[string]http.HandlerFunc{
		"status 500": func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, "boom", http.StatusInternalServerError)
		},
		"not json": func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, "not json")
		},
	} {
		t.Run(name, func(t *testing.T) {
			srv := ssrStub(t, h)
			ssrClient(t, srv.URL, 2*time.Second).Get("/login").AssertOK().
				AssertSee(clientScript).
				AssertSee(clientContainer)
		})
	}
}

func TestSSRHungFallsBackWithinTimeout(t *testing.T) {
	release := make(chan struct{})
	srv := ssrStub(t, func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-release:
		case <-r.Context().Done():
		}
	})
	// Cleanups run last-in first-out: release the handler before
	// srv.Close (registered by ssrStub) waits for it.
	t.Cleanup(func() { close(release) })

	c := ssrClient(t, srv.URL, 200*time.Millisecond)
	start := time.Now()
	res := c.Get("/login")
	if d := time.Since(start); d >= 2*time.Second {
		t.Fatalf("GET /login took %s with a hung SSR server and a 200ms timeout", d)
	}
	res.AssertOK().AssertSee(clientScript).AssertSee(clientContainer)
}

// SSR is for full page loads only: an Inertia visit gets JSON, rendered by
// the client that is already running.
func TestSSRNotUsedForInertiaVisits(t *testing.T) {
	var calls atomic.Int64
	srv := ssrStub(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"head":[],"body":"<div data-server-rendered=\"true\" id=\"app\"></div>"}`)
	})
	ssrClient(t, srv.URL, 2*time.Second).Inertia(http.MethodGet, "/login", nil).AssertOK().
		AssertInertia("Auth/Login")
	if n := calls.Load(); n != 0 {
		t.Fatalf("an Inertia visit called the SSR server %d times", n)
	}
}

// A server-rendered page has exactly one <title>: the SSR head's, not the
// root template's as well. A client-rendered fallback keeps the root
// template's.
func TestSSROneTitle(t *testing.T) {
	srv := ssrStub(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"head":["<title inertia>X</title>"],"body":"<div data-server-rendered=\"true\" id=\"app\">SSR</div>"}`)
	})
	res := ssrClient(t, srv.URL, 2*time.Second).Get("/login").AssertOK().AssertSee("<title inertia>X</title>")
	if n := strings.Count(res.Body, "<title"); n != 1 {
		t.Fatalf("server-rendered /login has %d <title> tags, want 1\n%s", n, res.Body)
	}

	down := httptest.NewServer(http.NotFoundHandler())
	url := down.URL
	down.Close()
	res = ssrClient(t, url, 2*time.Second).Get("/login").AssertOK().
		AssertSee(clientContainer).
		AssertSee("<title inertia>" + tests.AppName + "</title>")
	if n := strings.Count(res.Body, "<title"); n != 1 {
		t.Fatalf("client-rendered /login has %d <title> tags, want 1\n%s", n, res.Body)
	}
}
