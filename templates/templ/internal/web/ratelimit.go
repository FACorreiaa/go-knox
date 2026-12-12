package web

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/labstack/echo/v5"
	"github.com/labstack/echo/v5/middleware"
)

// Throttle allows limit requests per time window for each key. The counters
// live in memory in this process, so call Throttle once per server (inside
// route registration), not at package level. A denied request gets a 429.
func Throttle(limit int, per time.Duration, key func(c *echo.Context) string) echo.MiddlewareFunc {
	store := middleware.NewRateLimiterMemoryStoreWithConfig(middleware.RateLimiterMemoryStoreConfig{
		Rate:      float64(limit) / per.Seconds(),
		Burst:     limit,
		ExpiresIn: per,
	})
	return middleware.RateLimiterWithConfig(middleware.RateLimiterConfig{
		Store: store,
		IdentifierExtractor: func(c *echo.Context) (string, error) {
			return key(c), nil
		},
		DenyHandler: func(c *echo.Context, _ string, _ error) error {
			return echo.NewHTTPError(http.StatusTooManyRequests, "Too many attempts. Please try again later.")
		},
	})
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
