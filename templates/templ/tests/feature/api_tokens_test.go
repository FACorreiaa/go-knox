package feature_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"app/internal/auth"
	"app/tests"
)

func issueToken(t *testing.T, c *tests.Client, email, password string) string {
	t.Helper()
	r := c.PostJSON("/api/tokens", map[string]string{"email": email, "password": password, "device_name": "test"}).AssertStatus(201)
	_, rest, ok := strings.Cut(r.Body, `"token":"`)
	if !ok {
		t.Fatalf("no token in %s", r.Body)
	}
	tok, _, _ := strings.Cut(rest, `"`)
	return tok
}

func bearer(c *tests.Client, tok string) *tests.Client {
	return c.WithHeader("Authorization", "Bearer "+tok)
}

func TestIssueUseRevokeToken(t *testing.T) {
	c := tests.New(t)
	u := createUser(t)
	tok := issueToken(t, c, u.Email, "password")
	if !strings.Contains(tok, "|") {
		t.Fatalf("token = %q", tok)
	}
	b := bearer(c, tok)
	b.GetJSON("/api/user").AssertOK().AssertJSON(map[string]any{"email": u.Email})
	b.Delete("/api/tokens/current").AssertStatus(204)
	b.GetJSON("/api/user").AssertStatus(401)
}

func TestIssueTokenBadCredentials(t *testing.T) {
	c := tests.New(t)
	u := createUser(t)
	want := map[string]any{"message": "The provided credentials are incorrect.", "status": 422}
	wrong := c.PostJSON("/api/tokens", map[string]string{"email": u.Email, "password": "nope", "device_name": "d"}).AssertStatus(422)
	wrong.AssertJSON(want)
	unknown := c.PostJSON("/api/tokens", map[string]string{"email": "no@example.com", "password": "nope", "device_name": "d"}).AssertStatus(422)
	unknown.AssertJSON(want)
	if wrong.Body != unknown.Body {
		t.Fatalf("bodies differ: %s vs %s", wrong.Body, unknown.Body)
	}
	c.PostJSON("/api/tokens", map[string]string{"email": u.Email, "password": "password"}).AssertStatus(422)
	c.PostJSON("/api/tokens", map[string]string{}).AssertStatus(422)
}

func TestAPIRejectsMalformedBearer(t *testing.T) {
	c := tests.New(t)
	u := createUser(t)
	valid := issueToken(t, c, u.Email, "password")
	id, _, _ := strings.Cut(valid, "|")
	for _, h := range []string{"", "Bearer", "Bearer nopipe", "Bearer abc|secret", "Bearer 99999999999999999999|x",
		"Bearer 1|", "Basic dXNlcjpwYXNz", "Bearer " + id + "|wrongsecret", "Bearer 0|x", "Bearer -1|x"} {
		cl := c
		if h != "" {
			cl = c.WithHeader("Authorization", h)
		}
		r := cl.GetJSON("/api/user").AssertStatus(401)
		if got := r.Header.Get("WWW-Authenticate"); got != "Bearer" {
			t.Errorf("%q: WWW-Authenticate = %q", h, got)
		}
		r.AssertJSON(map[string]any{"message": "Unauthenticated.", "status": 401})
	}
}

func TestBearerSchemeCaseInsensitive(t *testing.T) {
	c := tests.New(t)
	u := createUser(t)
	tok := issueToken(t, c, u.Email, "password")
	c.WithHeader("Authorization", "bearer "+tok).GetJSON("/api/user").AssertOK()
}

func TestExpiredTokenRejected(t *testing.T) {
	c := tests.New(t)
	u := createUser(t)
	past := time.Now().Add(-time.Minute)
	tok, err := auth.IssueToken(context.Background(), tests.DB(t), u.ID, "old", &past)
	if err != nil {
		t.Fatal(err)
	}
	bearer(c, tok).GetJSON("/api/user").AssertStatus(401)
}

func TestAPIPostWithoutCSRFAndNoSessionCookie(t *testing.T) {
	c := tests.New(t).WithoutFetchMetadata()
	u := createUser(t)
	body := map[string]string{"email": u.Email, "password": "password", "device_name": "d"}
	r := c.PostJSON("/api/tokens", body).AssertStatus(201)
	if len(r.Cookies("session")) != 0 || r.Header.Get("Set-Cookie") != "" {
		t.Fatalf("Set-Cookie on /api: %v", r.Header.Values("Set-Cookie"))
	}
	for _, r := range []*tests.Response{
		c.GetJSON("/api/version"),
		c.GetJSON("/api/user"),
		c.PostJSON("/api/tokens", map[string]string{}),
	} {
		if v := r.Header.Values("Set-Cookie"); len(v) != 0 {
			t.Fatalf("Set-Cookie on /api: %v", v)
		}
	}
}

func TestLastUsedAtThrottled(t *testing.T) {
	c := tests.New(t)
	u := createUser(t)
	tok := issueToken(t, c, u.Email, "password")
	b := bearer(c, tok)
	db := tests.DB(t)
	ctx := context.Background()
	read := func() *time.Time {
		var ts *time.Time
		if err := db.QueryRow(ctx, `SELECT last_used_at FROM personal_access_tokens`).Scan(&ts); err != nil {
			t.Fatal(err)
		}
		return ts
	}
	if read() != nil {
		t.Fatal("last_used_at set before use")
	}
	b.GetJSON("/api/user").AssertOK()
	first := read()
	if first == nil {
		t.Fatal("last_used_at not set")
	}
	b.GetJSON("/api/user").AssertOK()
	if second := read(); !second.Equal(*first) {
		t.Fatalf("updated within a minute: %v -> %v", first, second)
	}
	if _, err := db.Exec(ctx, `UPDATE personal_access_tokens SET last_used_at = now() - interval '2 minutes'`); err != nil {
		t.Fatal(err)
	}
	old := read()
	b.GetJSON("/api/user").AssertOK()
	if now := read(); !now.After(*old) {
		t.Fatalf("not updated after 2 minutes: %v -> %v", old, now)
	}
}

func TestIssueTokenThrottled(t *testing.T) {
	c := tests.New(t)
	body := map[string]string{"email": "x@example.com", "password": "p", "device_name": "d"}
	for i := 0; i < 5; i++ {
		c.PostJSON("/api/tokens", body).AssertStatus(422)
	}
	c.PostJSON("/api/tokens", body).AssertStatus(429).AssertJSON(map[string]any{"status": 429})
}
