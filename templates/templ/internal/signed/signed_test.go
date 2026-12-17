package signed

import (
	"net/url"
	"strings"
	"testing"
	"time"
)

var (
	key = []byte("0123456789abcdef0123456789abcdef")
	now = time.Unix(1_800_000_000, 0)
)

func signedURL(t *testing.T) *url.URL {
	t.Helper()
	u, _ := url.Parse("http://app.test/email/verify/42/abc?b=2&a=1")
	out := New(key).Sign(*u, now.Add(time.Hour))
	p, err := url.Parse(out)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestSignVerifyRoundTrip(t *testing.T) {
	u := signedURL(t)
	if u.Query().Get("expires") == "" || u.Query().Get("signature") == "" {
		t.Fatalf("missing params: %s", u)
	}
	if err := New(key).Verify(u, now, "a", "b"); err != nil {
		t.Fatal(err)
	}
	if err := New([]byte("another key another key another!")).Verify(u, now, "a", "b"); err != ErrInvalidSignature {
		t.Fatalf("other key: %v", err)
	}
}

func TestVerifyRejectsTamperedPathQueryOrSignature(t *testing.T) {
	s := New(key)
	u := signedURL(t)

	p := *u
	p.Path = strings.Replace(p.Path, "/42/", "/43/", 1)
	if err := s.Verify(&p, now, "a", "b"); err != ErrInvalidSignature {
		t.Fatalf("path: %v", err)
	}

	q := *u
	qq := q.Query()
	qq.Set("a", "9")
	q.RawQuery = qq.Encode()
	if err := s.Verify(&q, now, "a", "b"); err != ErrInvalidSignature {
		t.Fatalf("changed signed param: %v", err)
	}

	r := *u
	rq := r.Query()
	rq.Del("b")
	r.RawQuery = rq.Encode()
	if err := s.Verify(&r, now, "a", "b"); err != ErrInvalidSignature {
		t.Fatalf("removed signed param: %v", err)
	}

	g := *u
	gq := g.Query()
	sig := gq.Get("signature")
	flip := "0"
	if sig[0] == '0' {
		flip = "1"
	}
	gq.Set("signature", flip+sig[1:])
	g.RawQuery = gq.Encode()
	if err := s.Verify(&g, now, "a", "b"); err != ErrInvalidSignature {
		t.Fatalf("signature: %v", err)
	}

	m := *u
	mq := m.Query()
	mq.Del("signature")
	m.RawQuery = mq.Encode()
	if err := s.Verify(&m, now, "a", "b"); err != ErrInvalidSignature {
		t.Fatalf("missing signature: %v", err)
	}
}

func TestVerifyRejectsExpired(t *testing.T) {
	u := signedURL(t)
	exp := now.Add(time.Hour)
	if err := New(key).Verify(u, exp, "a", "b"); err != nil {
		t.Fatalf("at expiry: %v", err)
	}
	if err := New(key).Verify(u, exp.Add(time.Second), "a", "b"); err != ErrExpired {
		t.Fatalf("got %v", err)
	}
}

func TestVerifyIgnoresQueryOrder(t *testing.T) {
	u := signedURL(t)
	q := u.Query()
	reordered := *u
	reordered.RawQuery = "signature=" + q.Get("signature") + "&expires=" + q.Get("expires") + "&a=1&b=2"
	if err := New(key).Verify(&reordered, now, "a", "b"); err != nil {
		t.Fatal(err)
	}
}

func TestVerifyTamperedExpiresIsInvalid(t *testing.T) {
	u := signedURL(t)
	q := u.Query()
	q.Set("expires", "9999999999")
	u.RawQuery = q.Encode()
	if err := New(key).Verify(u, now, "a", "b"); err != ErrInvalidSignature {
		t.Fatalf("got %v", err)
	}
}

// A mail scanner or click tracker may append its own parameters. They are not
// signed, so they do not break the link.
func TestVerifyIgnoresAppendedParams(t *testing.T) {
	u := signedURL(t)
	u.RawQuery += "&utm_source=newsletter&fbclid=x1"
	if err := New(key).Verify(u, now, "a", "b"); err != nil {
		t.Fatal(err)
	}
}

// A second value for a signed parameter is a change to it, not an extra.
func TestVerifyRejectsRepeatedSignedParam(t *testing.T) {
	for _, extra := range []string{"&expires=9999999999", "&a=9"} {
		u := signedURL(t)
		u.RawQuery += extra
		if err := New(key).Verify(u, now, "a", "b"); err != ErrInvalidSignature {
			t.Fatalf("%s: got %v", extra, err)
		}
	}
}

// Every parameter the URL had at Sign time stays covered: a caller that
// forgets to name one gets a rejection, never an unchecked parameter.
func TestVerifyRejectsUnnamedSignedParam(t *testing.T) {
	if err := New(key).Verify(signedURL(t), now, "a"); err != ErrInvalidSignature {
		t.Fatalf("got %v", err)
	}
}
