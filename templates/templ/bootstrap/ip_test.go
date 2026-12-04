package bootstrap

import (
	"io"
	"log/slog"
	"net/http/httptest"
	"testing"
)

func TestIPExtractor(t *testing.T) {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	cases := []struct {
		name    string
		proxies []string
		peer    string
		xff     string
		want    string
	}{
		{"no proxies ignores XFF", nil, "10.0.0.5:1", "203.0.113.9", "10.0.0.5"},
		{"trusted CIDR uses XFF", []string{"10.0.0.0/8"}, "10.0.0.5:1", "203.0.113.9", "203.0.113.9"},
		{"trusted bare IP uses XFF", []string{" 10.0.0.5 "}, "10.0.0.5:1", "203.0.113.9", "203.0.113.9"},
		{"untrusted peer ignores XFF", []string{"10.0.0.0/8"}, "198.51.100.7:1", "203.0.113.9", "198.51.100.7"},
		{"private peer not trusted by default", []string{"10.0.0.0/8"}, "192.168.1.2:1", "203.0.113.9", "192.168.1.2"},
		{"loopback not trusted by default", []string{"10.0.0.0/8"}, "127.0.0.1:1", "203.0.113.9", "127.0.0.1"},
		{"spoofed chain stops at first untrusted", []string{"10.0.0.0/8"}, "10.0.0.5:1", "1.1.1.1, 203.0.113.9", "203.0.113.9"},
		{"only invalid entries falls back to direct", []string{"nonsense", ""}, "10.0.0.5:1", "203.0.113.9", "10.0.0.5"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest("GET", "/", nil)
			req.RemoteAddr = tc.peer
			req.Header.Set("X-Forwarded-For", tc.xff)
			if got := ipExtractor(tc.proxies, log)(req); got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}
