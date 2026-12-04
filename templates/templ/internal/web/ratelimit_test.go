package web_test

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/labstack/echo/v5"

	"app/internal/web"
)

func keyFor(email string) string {
	form := url.Values{"email": {email}}.Encode()
	req := httptest.NewRequest(http.MethodPost, "/login", strings.NewReader(form))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.RemoteAddr = "192.0.2.7:1234"
	return web.KeyIPEmail(echo.New().NewContext(req, httptest.NewRecorder()))
}

func TestKeyIPEmailHashesTheEmail(t *testing.T) {
	short := keyFor("ada@example.com")
	if !strings.HasPrefix(short, "192.0.2.7|") {
		t.Fatalf("key %q does not start with the IP", short)
	}
	if strings.Contains(short, "ada") || strings.Contains(short, "example") {
		t.Fatalf("key %q contains the raw email", short)
	}
	if got := keyFor("  ADA@Example.com "); got != short {
		t.Fatalf("case/space variant keyed %q, want %q", got, short)
	}
	if keyFor("bob@example.com") == short {
		t.Fatal("different emails share a key")
	}
	long := keyFor(strings.Repeat("x", 10000) + "@example.com")
	if len(long) != len(short) {
		t.Fatalf("key length %d for a long email, want %d (bounded)", len(long), len(short))
	}
}
