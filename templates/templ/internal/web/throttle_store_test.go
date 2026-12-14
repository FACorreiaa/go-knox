package web

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/labstack/echo/v5"
)

// Keys come from requests, so a key unused for a whole window must be
// dropped, or a flood of distinct keys would grow the store without bound.
func TestThrottleStoreDropsIdleKeys(t *testing.T) {
	now := time.Unix(0, 0)
	s := newThrottleStore(func() time.Time { return now }, 5, time.Minute)
	for _, k := range []string{"a", "b", "c"} {
		if ok, _ := s.Allow(k); !ok {
			t.Fatalf("first request for %q refused", k)
		}
	}
	now = now.Add(time.Minute + time.Second)
	if ok, _ := s.Allow("d"); !ok {
		t.Fatal("first request for d refused")
	}
	if len(s.buckets) != 1 {
		t.Fatalf("buckets = %d, want 1 (only d)", len(s.buckets))
	}
}

// A throttled response says when to retry, and every response carries the
// limit and what is left of it, as Echo's own store does.
func TestThrottleSetsRateLimitHeaders(t *testing.T) {
	now := time.Unix(0, 0)
	e := echo.New()
	e.GET("/", func(c *echo.Context) error { return c.NoContent(http.StatusNoContent) },
		Throttle(func() time.Time { return now }, 5, time.Minute, KeyIP))
	get := func() *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		e.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
		return rec
	}
	rec := get()
	if rec.Code != http.StatusNoContent || rec.Header().Get("X-RateLimit-Limit") != "5" || rec.Header().Get("X-RateLimit-Remaining") != "4" {
		t.Fatalf("first: %d limit=%q remaining=%q", rec.Code, rec.Header().Get("X-RateLimit-Limit"), rec.Header().Get("X-RateLimit-Remaining"))
	}
	for range 4 {
		get()
	}
	rec = get()
	if rec.Code != http.StatusTooManyRequests || rec.Header().Get("Retry-After") != "12" || rec.Header().Get("X-RateLimit-Remaining") != "0" {
		t.Fatalf("denied: %d retry-after=%q remaining=%q", rec.Code, rec.Header().Get("Retry-After"), rec.Header().Get("X-RateLimit-Remaining"))
	}
}
