// Package auth holds session authentication: password hashing, credential
// checks, login and logout, the intended-URL redirect and the guards in
// middleware.go.
package auth

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/alexedwards/scs/v2"
	"golang.org/x/crypto/bcrypt"

	"app/models"
)

var (
	// ErrPasswordTooLong is returned for passwords over bcrypt's 72-byte limit.
	ErrPasswordTooLong = errors.New("password is longer than 72 bytes")
	// ErrInvalidCredentials covers both an unknown email and a wrong password.
	ErrInvalidCredentials = errors.New("invalid credentials")
)

// Session keys.
const (
	userIDKey         = "user_id"
	sessionVersionKey = "session_version"
	// rememberMeKey is the key scs's RememberMe stores.
	rememberMeKey = "__rememberMe"
	// IntendedKey holds the URL a guest asked for before being sent to log in.
	IntendedKey = "url.intended"
)

// dummyHash is compared against when the email is unknown, so that path takes
// as long as a wrong password. Its cost is bcrypt.DefaultCost (see the test).
const dummyHash = "$2a$10$784AJIdU66xozNYZKAwAVuwrm27RMJG.DntB8vT9uAidhGC4Papz."

// HashPassword hashes pw with bcrypt.DefaultCost.
func HashPassword(pw string) (string, error) {
	if len(pw) > 72 {
		return "", ErrPasswordTooLong
	}
	h, err := bcrypt.GenerateFromPassword([]byte(pw), bcrypt.DefaultCost)
	return string(h), err
}

// Attempt returns the user with this email (any case) and password, or
// ErrInvalidCredentials.
func Attempt(ctx context.Context, db models.DB, email, password string) (*models.User, error) {
	u, err := models.FindUserByEmail(ctx, db, email)
	if errors.Is(err, models.ErrNotFound) {
		_ = bcrypt.CompareHashAndPassword([]byte(dummyHash), []byte(password))
		return nil, ErrInvalidCredentials
	}
	if err != nil {
		return nil, err
	}
	if bcrypt.CompareHashAndPassword([]byte(u.Password), []byte(password)) != nil {
		return nil, ErrInvalidCredentials
	}
	return u, nil
}

// Login starts an authenticated session for u under a new token. A remembered
// login gets a persistent cookie and a server-side deadline of rememberFor;
// otherwise the cookie lasts for the browser session and the store keeps the
// default lifetime.
func Login(ctx context.Context, sm *scs.SessionManager, u *models.User, remember bool, rememberFor time.Duration) error {
	if err := sm.RenewToken(ctx); err != nil {
		return err
	}
	sm.Put(ctx, userIDKey, u.ID)
	sm.Put(ctx, sessionVersionKey, u.SessionVersion)
	// Set either way, so a session that was remembered before is not anymore.
	sm.RememberMe(ctx, remember)
	if remember {
		// After RenewToken, which resets the deadline to now+Lifetime.
		sm.SetDeadline(ctx, time.Now().Add(rememberFor))
	}
	return nil
}

// Logout deletes the session; the response expires the cookie.
func Logout(ctx context.Context, sm *scs.SessionManager) error {
	return sm.Destroy(ctx)
}

// SetIntended remembers r's path and query, for Intended after login. Only GET
// requests are remembered: redirecting back to a form POST would be a GET.
func SetIntended(ctx context.Context, sm *scs.SessionManager, r *http.Request) {
	if r.Method != http.MethodGet {
		return
	}
	sm.Put(ctx, IntendedKey, r.URL.RequestURI())
}

// Intended pops the remembered URL and returns it if it is a path on this
// site, or fallback otherwise.
func Intended(ctx context.Context, sm *scs.SessionManager, fallback string) string {
	target := sm.PopString(ctx, IntendedKey)
	if !isLocalPath(target) {
		return fallback
	}
	return target
}

// isLocalPath rejects anything a browser could resolve to another host:
// "//host", "/\host" (browsers treat \ as /) and absolute URLs.
func isLocalPath(s string) bool {
	if !strings.HasPrefix(s, "/") || strings.HasPrefix(s, "//") || strings.HasPrefix(s, `/\`) {
		return false
	}
	u, err := url.Parse(s)
	return err == nil && u.Scheme == "" && u.Host == ""
}
