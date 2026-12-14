package feature_test

import (
	"io"
	"net/http"
	"net/http/httptest"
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

// ssrStub starts an httptest server whose POST /render runs h. It is closed
// when the test ends.
func ssrStub(t *testing.T, h http.HandlerFunc) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("POST /render", h)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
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
	srv := ssrStub(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"head":["<meta name=\"ssr\" content=\"1\">"],"body":"<div data-server-rendered=\"true\" id=\"app\">SSR</div>"}`)
	})
	ssrClient(t, srv.URL, 2*time.Second).Get("/login").AssertOK().
		AssertSee(head).
		AssertSee(body).
		AssertDontSee(clientContainer)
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
