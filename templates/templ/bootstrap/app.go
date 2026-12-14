// Package bootstrap assembles the HTTP server and the command list.
package bootstrap

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"strings"

	"github.com/labstack/echo/v5"
	"github.com/labstack/echo/v5/middleware"

	"app/commands"
	"app/config"
	"app/events"
	"app/internal/auth"
	"app/internal/web"
	"app/routes"
	"app/services"
)

// Boot registers the app's event listeners and broadcast channels. NewServer and queue:work both
// call it, once per Services.
func Boot(s *services.Services) {
	events.Register(s.Events, s)
	routes.Channels(s.Channels)
}

// NewServer builds the Echo instance: boot, middleware, then routes.
func NewServer(s *services.Services) *echo.Echo {
	Boot(s)
	e := echo.New()
	e.Logger = s.Log
	e.HTTPErrorHandler = web.ErrorHandler(s)
	e.IPExtractor = ipExtractor(s.Config.TrustedProxies, s.Log)

	e.Use(middleware.Recover())
	e.Use(requestLogger())
	// No route takes uploads; a larger body is refused with 413 before
	// sessions, CSRF or a handler read it.
	e.Use(middleware.BodyLimit(maxBodyBytes), readUnsizedBody)
	e.Use(skip(stateless, web.Sessions(s.Sessions)))
	e.Use(skip(stateless, auth.LoadUser(s.Sessions, s.DB)))
	// The XSRF-TOKEN cookie is readable by scripts (axios, Inertia), which send
	// it back as X-XSRF-TOKEN: a double-submit token. Forms send _csrf, which
	// csrfFormField moves into a header: Echo's own form lookup would also read
	// the URL query, and a token in a URL leaks through logs, history and the
	// Referer header.
	e.Use(skip(stateless, csrfFormField))
	e.Use(middleware.CSRFWithConfig(middleware.CSRFConfig{
		Skipper:        stateless,
		TokenLookup:    "header:X-XSRF-TOKEN,header:X-CSRF-Token",
		CookieName:     "XSRF-TOKEN",
		CookiePath:     "/",
		CookieHTTPOnly: false,
		CookieSecure:   !s.Config.IsLocal(),
		CookieSameSite: http.SameSiteLaxMode,
		// A missing token is a 400 by default; any CSRF failure is a 403 here.
		ErrorHandler: func(_ *echo.Context, err error) error {
			return echo.NewHTTPError(http.StatusForbidden, "CSRF token mismatch").Wrap(err)
		},
	}))

	routes.Web(e, s)
	routes.API(e.Group("/api"), s)
	return e
}

// maxBodyBytes caps every request body.
const maxBodyBytes = 1 << 20

// readUnsizedBody reads a body sent without a Content-Length into memory, up
// to maxBodyBytes. BodyLimit refuses a declared length up front, but an
// unsized body only trips the limit while it is read, and the form parsers
// that read it drop that error, so a handler would see a truncated body.
func readUnsizedBody(next echo.HandlerFunc) echo.HandlerFunc {
	return func(c *echo.Context) error {
		r := c.Request()
		if r.ContentLength >= 0 || r.Body == nil || r.Body == http.NoBody {
			return next(c)
		}
		b, err := io.ReadAll(r.Body)
		if errors.Is(err, echo.ErrStatusRequestEntityTooLarge) {
			return err
		}
		if err != nil {
			return echo.ErrBadRequest.Wrap(err)
		}
		r.Body = io.NopCloser(bytes.NewReader(b))
		r.ContentLength = int64(len(b))
		return next(c)
	}
}

// csrfFormField copies the _csrf field of a form body into the X-CSRF-Token
// header, unless a CSRF header is already set. It reads the body only, never
// the URL query.
func csrfFormField(next echo.HandlerFunc) echo.HandlerFunc {
	return func(c *echo.Context) error {
		r := c.Request()
		if r.Header.Get("X-XSRF-TOKEN") == "" && r.Header.Get("X-CSRF-Token") == "" {
			if v := r.PostFormValue("_csrf"); v != "" {
				r.Header.Set("X-CSRF-Token", v)
			}
		}
		return next(c)
	}
}

// requestLogger is Echo's middleware.RequestLogger with the same fields and
// levels, except that a /reset-password/<token> URI is logged as
// "/reset-password/[redacted]", without its query: the path holds a live
// reset token and the query the account's email.
func requestLogger() echo.MiddlewareFunc {
	return middleware.RequestLoggerWithConfig(middleware.RequestLoggerConfig{
		LogLatency:       true,
		LogRemoteIP:      true,
		LogHost:          true,
		LogMethod:        true,
		LogURI:           true,
		LogRequestID:     true,
		LogUserAgent:     true,
		LogStatus:        true,
		LogContentLength: true,
		LogResponseSize:  true,
		// As RequestLogger: the error goes to the error handler, so the
		// logged status is the one sent.
		HandleError: true,
		LogValuesFunc: func(c *echo.Context, v middleware.RequestLoggerValues) error {
			uri := v.URI
			if p, redacted := web.LogPath(c.Request().URL.Path); redacted {
				uri = p
			}
			level, msg := slog.LevelInfo, "REQUEST"
			attrs := []slog.Attr{
				slog.String("method", v.Method),
				slog.String("uri", uri),
				slog.Int("status", v.Status),
				slog.Duration("latency", v.Latency),
				slog.String("host", v.Host),
				slog.String("bytes_in", v.ContentLength),
				slog.Int64("bytes_out", v.ResponseSize),
				slog.String("user_agent", v.UserAgent),
				slog.String("remote_ip", v.RemoteIP),
				slog.String("request_id", v.RequestID),
			}
			if v.Error != nil {
				level, msg = slog.LevelError, "REQUEST_ERROR"
				attrs = append(attrs, slog.String("error", v.Error.Error()))
			}
			c.Logger().LogAttrs(context.Background(), level, msg, attrs...)
			return nil
		},
	})
}

// stateless requests (assets, health check, /api, PWA files) skip sessions and
// CSRF, so they never touch the session table. The PWA paths 404 in an app
// without --pwa; a service worker update check hits /sw.js on every full load.
func stateless(c *echo.Context) bool {
	p := c.Request().URL.Path
	return strings.HasPrefix(p, "/build/") || p == "/up" || p == "/favicon.ico" ||
		p == "/api" || strings.HasPrefix(p, "/api/") ||
		p == "/sw.js" || p == "/manifest.webmanifest" || strings.HasPrefix(p, "/pwa/")
}

func skip(skipper func(*echo.Context) bool, mw echo.MiddlewareFunc) echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		wrapped := mw(next)
		return func(c *echo.Context) error {
			if skipper(c) {
				return next(c)
			}
			return wrapped(c)
		}
	}
}

// ipExtractor trusts X-Forwarded-For only from the configured proxies. With
// none configured the peer address is used as is.
func ipExtractor(proxies []string, log *slog.Logger) echo.IPExtractor {
	opts := []echo.TrustOption{
		echo.TrustLoopback(false),
		echo.TrustLinkLocal(false),
		echo.TrustPrivateNet(false),
	}
	n := 0
	for _, p := range proxies {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		ipNet, err := parseCIDR(p)
		if err != nil {
			log.Warn("TRUSTED_PROXIES: ignoring invalid entry", "entry", p, "error", err)
			continue
		}
		opts = append(opts, echo.TrustIPRange(ipNet))
		n++
	}
	if n == 0 {
		return echo.ExtractIPDirect()
	}
	return echo.ExtractIPFromXFFHeader(opts...)
}

func parseCIDR(s string) (*net.IPNet, error) {
	if strings.Contains(s, "/") {
		_, n, err := net.ParseCIDR(s)
		return n, err
	}
	ip := net.ParseIP(s)
	if ip == nil {
		return nil, fmt.Errorf("not an IP or CIDR")
	}
	bits := 128
	if ip.To4() != nil {
		ip, bits = ip.To4(), 32
	}
	return &net.IPNet{IP: ip, Mask: net.CIDRMask(bits, bits)}, nil
}

// Routes returns a function listing the routes of a server built without a
// database, for route:list.
func Routes(cfg config.Config) func() echo.Routes {
	return func() echo.Routes {
		s := services.New(cfg, nil, nil, nil) // no DB: sessions in memory, never used
		return NewServer(s).Router().Routes()
	}
}

// Commands is the one list of every CLI command.
func Commands(cfg config.Config) []commands.Command {
	log := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: cfg.LogLevel}))
	return []commands.Command{
		&commands.Serve{Config: cfg, Log: log, NewServer: NewServer},
		&commands.RouteList{Routes: Routes(cfg)},
		&commands.Inspire{},
		&commands.Work{Config: cfg, Log: log, Boot: Boot},
		&commands.Migrate{DatabaseURL: cfg.DatabaseURL},
		&commands.MigrateFresh{DatabaseURL: cfg.DatabaseURL},
		&commands.MakeMigration{},
		&commands.Seed{DatabaseURL: cfg.DatabaseURL, Local: cfg.IsLocal()},
		&commands.KeyGenerate{Out: os.Stdout},
		&commands.TokenCreate{DatabaseURL: cfg.DatabaseURL, Out: os.Stdout},
		&commands.TokenPrune{DatabaseURL: cfg.DatabaseURL, Out: os.Stdout},
	}
}
