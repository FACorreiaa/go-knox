package web_test

import (
	"io"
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

// jsonCtx builds a POST /login carrying body as JSON from the same IP as keyFor.
func jsonCtx(body string) *echo.Context {
	req := httptest.NewRequest(http.MethodPost, "/login", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json; charset=utf-8")
	req.RemoteAddr = "192.0.2.7:1234"
	return echo.New().NewContext(req, httptest.NewRecorder())
}

func TestThrottleKeyIPEmailReadsJSON(t *testing.T) {
	form := keyFor("ada@x.io")
	if got := web.KeyIPEmail(jsonCtx(`{"email":" Ada@x.io "}`)); got != form {
		t.Fatalf("JSON key %q, want the form key %q", got, form)
	}
	if web.KeyIPEmail(jsonCtx(`{"email":"bob@x.io"}`)) == form {
		t.Fatal("different JSON emails share a key")
	}

	// The handler can still bind the body after the key is read.
	c := jsonCtx(`{"email":"ada@x.io","password":"secret"}`)
	web.KeyIPEmail(c)
	var in struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if err := c.Bind(&in); err != nil {
		t.Fatalf("bind after key: %v", err)
	}
	if in.Email != "ada@x.io" || in.Password != "secret" {
		t.Fatalf("bound %+v after the key was read", in)
	}

	// A JSON body never falls back to the form or query string.
	q := httptest.NewRequest(http.MethodPost, "/login?email=ada@x.io", strings.NewReader(`{}`))
	q.Header.Set("Content-Type", "application/json")
	q.RemoteAddr = "192.0.2.7:1234"
	if web.KeyIPEmail(echo.New().NewContext(q, httptest.NewRecorder())) == form {
		t.Fatal("JSON request keyed on the query-string email")
	}
}

func TestThrottleKeyIPEmailBadJSON(t *testing.T) {
	empty := keyFor("")
	big := `{"email":"ada@x.io","pad":"` + strings.Repeat("x", 1<<20) + `"}`
	for name, body := range map[string]string{
		"malformed":    `{"email":`,
		"not a string": `{"email":42}`,
		"oversize":     big,
	} {
		c := jsonCtx(body)
		if got := web.KeyIPEmail(c); got != empty {
			t.Errorf("%s: key %q, want the empty-email key %q", name, got, empty)
		}
		// The handler still sees the whole body.
		b, err := io.ReadAll(c.Request().Body)
		if err != nil || string(b) != body {
			t.Errorf("%s: body after key has %d bytes (err %v), want %d", name, len(b), err, len(body))
		}
	}
}

// TestThrottleKeyIPEmailIgnoresQuery checks that the key reads the email from
// the body only, as the auth handlers do, never from the URL query.
func TestThrottleKeyIPEmailIgnoresQuery(t *testing.T) {
	a := keyFor("a@x.io")
	if got := web.KeyIPEmail(jsonCtxAt("/login?email=b@x.io", `{"email":"a@x.io"}`)); got != a {
		t.Fatalf("JSON body with ?email=: key %q, want the body's key %q", got, a)
	}

	formAt := func(target, body string) *echo.Context {
		req := httptest.NewRequest(http.MethodPost, target, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.RemoteAddr = "192.0.2.7:1234"
		return echo.New().NewContext(req, httptest.NewRecorder())
	}
	if got := web.KeyIPEmail(formAt("/login?email=b@x.io", "email=a@x.io")); got != a {
		t.Fatalf("form body with ?email=: key %q, want the body's key %q", got, a)
	}
	if got := web.KeyIPEmail(formAt("/login?email=b@x.io", "password=x")); got != keyFor("") {
		t.Fatalf("form body without email, ?email= set: key %q, want the empty-email key", got)
	}
}

// jsonCtxAt is jsonCtx with a request target.
func jsonCtxAt(target, body string) *echo.Context {
	req := httptest.NewRequest(http.MethodPost, target, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.RemoteAddr = "192.0.2.7:1234"
	return echo.New().NewContext(req, httptest.NewRecorder())
}
