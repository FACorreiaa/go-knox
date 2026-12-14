package web

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"math"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/labstack/echo/v5"
	"github.com/labstack/echo/v5/middleware"
	"golang.org/x/time/rate"
)

// Throttle allows limit requests per time window for each key. The counters
// live in memory in this process, so call Throttle once per server (inside
// route registration), not at package level. A denied request gets a 429.
// now is the throttle's clock: services.Services.Now, which tests freeze.
func Throttle(now func() time.Time, limit int, per time.Duration, key func(c *echo.Context) string) echo.MiddlewareFunc {
	return middleware.RateLimiterWithConfig(middleware.RateLimiterConfig{
		Store: newThrottleStore(now, limit, per),
		IdentifierExtractor: func(c *echo.Context) (string, error) {
			return key(c), nil
		},
		DenyHandler: func(c *echo.Context, _ string, _ error) error {
			return echo.NewHTTPError(http.StatusTooManyRequests, "Too many attempts. Please try again later.")
		},
	})
}

// throttleStore is Echo's in-memory rate-limiter store with a clock passed
// in: a token bucket per key that refills limit tokens per window. Keys
// come from requests, so a key unused for a whole window is dropped.
type throttleStore struct {
	mu        sync.Mutex
	now       func() time.Time
	rate      rate.Limit
	burst     int
	per       time.Duration
	buckets   map[string]*bucket
	lastSweep time.Time
}

type bucket struct {
	*rate.Limiter
	lastSeen time.Time
}

func newThrottleStore(now func() time.Time, limit int, per time.Duration) *throttleStore {
	return &throttleStore{
		now:       now,
		rate:      rate.Limit(float64(limit) / per.Seconds()),
		burst:     limit,
		per:       per,
		buckets:   map[string]*bucket{},
		lastSweep: now(),
	}
}

// Allow takes one token from key's bucket, reporting whether there was one.
func (s *throttleStore) Allow(key string) (bool, error) {
	_, ok := s.take(key)
	return ok, nil
}

// AllowContext is Allow plus the headers Echo's own store sets:
// X-RateLimit-Limit and X-RateLimit-Remaining, and Retry-After (seconds)
// when the request is refused.
func (s *throttleStore) AllowContext(c *echo.Context, key string) (bool, error) {
	b, ok := s.take(key)
	h := c.Response().Header()
	h.Set(middleware.HeaderXRateLimitLimit, strconv.Itoa(s.burst))
	s.mu.Lock()
	defer s.mu.Unlock()
	t := s.now()
	h.Set(middleware.HeaderXRateLimitRemaining, strconv.Itoa(max(int(math.Floor(b.TokensAt(t))), 0)))
	if !ok {
		r := b.ReserveN(t, 1)
		if d := r.DelayFrom(t); d > 0 {
			h.Set(echo.HeaderRetryAfter, strconv.Itoa(int(math.Ceil(d.Seconds()))))
		}
		r.CancelAt(t)
	}
	return ok, nil
}

func (s *throttleStore) take(key string) (*bucket, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t := s.now()
	b, ok := s.buckets[key]
	if !ok {
		b = &bucket{Limiter: rate.NewLimiter(s.rate, s.burst)}
		s.buckets[key] = b
	}
	b.lastSeen = t
	if t.Sub(s.lastSweep) > s.per {
		for k, v := range s.buckets {
			if t.Sub(v.lastSeen) > s.per {
				delete(s.buckets, k)
			}
		}
		s.lastSweep = t
	}
	return b, b.AllowN(t, 1)
}

// KeyIP keys a throttle on the client IP.
func KeyIP(c *echo.Context) string { return c.RealIP() }

// KeyIPEmail keys a throttle on the client IP and the trimmed, lowercased
// "email" field of a form or JSON body (never the URL query), so one address
// cannot lock out every user behind a shared IP. The email is hashed, so a
// key's size does not depend on input.
func KeyIPEmail(c *echo.Context) string {
	sum := sha256.Sum256([]byte(strings.ToLower(strings.TrimSpace(emailField(c)))))
	return c.RealIP() + "|" + hex.EncodeToString(sum[:])
}

// maxKeyBody is how much of a JSON body KeyIPEmail reads looking for the email.
const maxKeyBody = 1 << 20

// emailField returns the request's "email" field from the body only, JSON or
// form, never from the URL query, as the auth handlers read it. A JSON body
// that is malformed or larger than maxKeyBody yields "", as a form without
// the field does. The body is restored, so the handler can still bind it.
func emailField(c *echo.Context) string {
	r := c.Request()
	// The media type is matched as c.Bind matches it, so the key reads
	// JSON exactly when the handler will bind JSON.
	mediaType, _, _ := strings.Cut(r.Header.Get(echo.HeaderContentType), ";")
	if strings.TrimSpace(mediaType) != echo.MIMEApplicationJSON {
		return r.PostFormValue("email")
	}
	if r.Body == nil || r.Body == http.NoBody {
		return ""
	}
	b, err := io.ReadAll(io.LimitReader(r.Body, maxKeyBody+1))
	r.Body = struct {
		io.Reader
		io.Closer
	}{io.MultiReader(bytes.NewReader(b), r.Body), r.Body}
	if err != nil || len(b) > maxKeyBody {
		return ""
	}
	var in struct {
		Email string `json:"email"`
	}
	if json.Unmarshal(b, &in) != nil {
		return ""
	}
	return in.Email
}
