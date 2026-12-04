// Package signed creates and verifies HMAC-signed, expiring URLs.
package signed

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

var (
	ErrInvalidSignature = errors.New("signed: invalid signature")
	ErrExpired          = errors.New("signed: link expired")
)

// Signer signs URLs with a secret key.
type Signer struct{ key []byte }

func New(key []byte) *Signer { return &Signer{key: key} }

// Sign returns u with expires and signature query parameters added. Any
// existing expires or signature parameter is replaced.
func (s *Signer) Sign(u url.URL, expires time.Time) string {
	q := u.Query()
	q.Del("signature")
	q.Set("expires", strconv.FormatInt(expires.Unix(), 10))
	u.RawQuery = q.Encode()
	q.Set("signature", s.mac(&u))
	u.RawQuery = q.Encode()
	return u.String()
}

// Verify checks the signature, then the expiry. A signature mismatch is
// ErrInvalidSignature even when the link is also expired.
func (s *Signer) Verify(u *url.URL, now time.Time) error {
	q := u.Query()
	got, err := hex.DecodeString(q.Get("signature"))
	if err != nil || !hmac.Equal(got, mustDecode(s.mac(u))) {
		return ErrInvalidSignature
	}
	exp, err := strconv.ParseInt(q.Get("expires"), 10, 64)
	if err != nil {
		return ErrInvalidSignature
	}
	if now.Unix() > exp {
		return ErrExpired
	}
	return nil
}

func mustDecode(h string) []byte {
	b, _ := hex.DecodeString(h)
	return b
}

// mac covers method GET, the path and the query sorted by key, without signature.
func (s *Signer) mac(u *url.URL) string {
	q := u.Query()
	q.Del("signature")
	keys := make([]string, 0, len(q))
	for k := range q {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	b.WriteString("GET\n")
	b.WriteString(u.EscapedPath())
	for _, k := range keys {
		vals := append([]string(nil), q[k]...)
		sort.Strings(vals)
		for _, v := range vals {
			b.WriteString("\n" + url.QueryEscape(k) + "=" + url.QueryEscape(v))
		}
	}
	h := hmac.New(sha256.New, s.key)
	h.Write([]byte(b.String()))
	return hex.EncodeToString(h.Sum(nil))
}
