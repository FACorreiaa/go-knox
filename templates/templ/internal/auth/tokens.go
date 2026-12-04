package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/labstack/echo/v5"

	"app/models"
)

// ErrInvalidToken covers every way a bearer token can be wrong: malformed,
// unknown, wrong secret, expired.
var ErrInvalidToken = errors.New("invalid token")

const (
	base62      = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz"
	secretLen   = 40
	randCeiling = 256 - 256%len(base62) // bytes at or above this are rejected: no modulo bias
)

// IssueToken stores a new token for the user and returns it in the form
// "<id>|<secret>". The plain value is not recoverable afterwards.
func IssueToken(ctx context.Context, db models.DB, userID int64, name string, expiresAt *time.Time) (string, error) {
	secret, err := randomBase62(secretLen)
	if err != nil {
		return "", err
	}
	hash := sha256.Sum256([]byte(secret))
	t := &models.PersonalAccessToken{UserID: userID, Name: name, TokenHash: hash[:], ExpiresAt: expiresAt}
	if err := models.CreateToken(ctx, db, t); err != nil {
		return "", err
	}
	return fmt.Sprintf("%d|%s", t.ID, secret), nil
}

func randomBase62(n int) (string, error) {
	out := make([]byte, 0, n)
	buf := make([]byte, 64)
	for len(out) < n {
		if _, err := rand.Read(buf); err != nil {
			return "", fmt.Errorf("generate token: %w", err)
		}
		for _, b := range buf {
			if int(b) >= randCeiling {
				continue
			}
			out = append(out, base62[int(b)%len(base62)])
			if len(out) == n {
				break
			}
		}
	}
	return string(out), nil
}

// FindToken resolves a plain "<id>|<secret>" token, or returns ErrInvalidToken.
func FindToken(ctx context.Context, db models.DB, plain string) (*models.PersonalAccessToken, error) {
	idStr, secret, ok := strings.Cut(plain, "|")
	if !ok || secret == "" {
		return nil, ErrInvalidToken
	}
	id, err := strconv.ParseInt(idStr, 10, 64)
	if err != nil || id <= 0 {
		return nil, ErrInvalidToken
	}
	t, err := models.FindToken(ctx, db, id)
	if errors.Is(err, models.ErrNotFound) {
		return nil, ErrInvalidToken
	}
	if err != nil {
		return nil, err
	}
	hash := sha256.Sum256([]byte(secret))
	if subtle.ConstantTimeCompare(hash[:], t.TokenHash) != 1 {
		return nil, ErrInvalidToken
	}
	if t.ExpiresAt != nil && !t.ExpiresAt.After(time.Now()) {
		return nil, ErrInvalidToken
	}
	return t, nil
}

type tokenKey struct{}

// WithToken returns a context carrying the token the request authenticated with.
func WithToken(ctx context.Context, t *models.PersonalAccessToken) context.Context {
	return context.WithValue(ctx, tokenKey{}, t)
}

// CurrentToken returns the token WithToken stored, if any.
func CurrentToken(ctx context.Context) (*models.PersonalAccessToken, bool) {
	t, ok := ctx.Value(tokenKey{}).(*models.PersonalAccessToken)
	return t, ok && t != nil
}

func unauthenticated(c *echo.Context) error {
	c.Response().Header().Set("WWW-Authenticate", "Bearer")
	return echo.NewHTTPError(http.StatusUnauthorized, "Unauthenticated.")
}

// RequireToken authenticates a request by its "Authorization: Bearer" token,
// without touching sessions. last_used_at is refreshed at most once a minute.
func RequireToken(db models.DB) echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c *echo.Context) error {
			scheme, plain, ok := strings.Cut(c.Request().Header.Get("Authorization"), " ")
			if !ok || !strings.EqualFold(scheme, "Bearer") {
				return unauthenticated(c)
			}
			ctx := c.Request().Context()
			t, err := FindToken(ctx, db, strings.TrimSpace(plain))
			if errors.Is(err, ErrInvalidToken) {
				return unauthenticated(c)
			}
			if err != nil {
				return err
			}
			u, err := models.FindUser(ctx, db, t.UserID)
			if errors.Is(err, models.ErrNotFound) {
				return unauthenticated(c)
			}
			if err != nil {
				return err
			}
			if err := models.TouchToken(ctx, db, t.ID); err != nil {
				return err
			}
			ctx = WithToken(models.WithUser(ctx, u), t)
			c.SetRequest(c.Request().WithContext(ctx))
			return next(c)
		}
	}
}
