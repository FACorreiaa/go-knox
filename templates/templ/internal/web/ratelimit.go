package web

import (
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

// KeyIPEmail keys a throttle on the client IP and the lowercased "email"
// form field, so one address cannot lock out every user behind a shared IP.
func KeyIPEmail(c *echo.Context) string {
	return c.RealIP() + "|" + strings.ToLower(strings.TrimSpace(c.FormValue("email")))
}
