package config

import (
	"os"
	"strings"
	"testing"
	"time"
)

func TestUIValidateRejectsBadTimeout(t *testing.T) {
	for _, d := range []time.Duration{0, -time.Second} {
		if err := (UI{SSRTimeout: d}).validate(); err == nil || !strings.Contains(err.Error(), "INERTIA_SSR_TIMEOUT") {
			t.Errorf("timeout %s: want an INERTIA_SSR_TIMEOUT error, got %v", d, err)
		}
	}
	if err := (UI{SSRTimeout: 2 * time.Second}).validate(); err != nil {
		t.Errorf("timeout 2s, no URL: %v", err)
	}
}

func TestUIValidateRejectsBadURL(t *testing.T) {
	// gonertia appends /render to the URL, and Inertia's server answers any
	// other path with a 200 and no page: so no path, query or fragment.
	for _, u := range []string{"localhost:13714", "ftp://x", "http://", "/render", "http://ssr:13714/x", "http://ssr:13714/render", "http://ssr:13714?a=1", "http://ssr:13714#f"} {
		if err := (UI{SSRURL: u, SSRTimeout: time.Second}).validate(); err == nil || !strings.Contains(err.Error(), "INERTIA_SSR_URL") {
			t.Errorf("url %q: want an INERTIA_SSR_URL error, got %v", u, err)
		}
	}
	for _, u := range []string{"http://ssr:13714", "https://ssr.example.com", "http://127.0.0.1:13714/"} {
		if err := (UI{SSRURL: u, SSRTimeout: time.Second}).validate(); err != nil {
			t.Errorf("url %q: %v", u, err)
		}
	}
}

// unsetenv removes key for the rest of the test and restores it afterwards.
func unsetenv(t *testing.T, key string) {
	t.Helper()
	t.Setenv(key, "") // registers the restore
	os.Unsetenv(key)
}

func TestLoadReadsSSR(t *testing.T) {
	t.Setenv("APP_ENV", "local")
	t.Setenv("APP_KEY", "")

	t.Setenv("INERTIA_SSR_URL", "http://ssr:13714")
	t.Setenv("INERTIA_SSR_TIMEOUT", "500ms")
	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if c.UI.SSRURL != "http://ssr:13714" || c.UI.SSRTimeout != 500*time.Millisecond {
		t.Fatalf("set: got URL %q, timeout %s", c.UI.SSRURL, c.UI.SSRTimeout)
	}

	unsetenv(t, "INERTIA_SSR_URL")
	unsetenv(t, "INERTIA_SSR_TIMEOUT")
	c, err = Load()
	if err != nil {
		t.Fatal(err)
	}
	if c.UI.SSRURL != "" || c.UI.SSRTimeout != 2*time.Second {
		t.Fatalf("unset: got URL %q, timeout %s; want \"\", 2s", c.UI.SSRURL, c.UI.SSRTimeout)
	}
}

// Load runs UI.validate, so a bad setting fails at startup.
func TestLoadRejectsZeroSSRTimeout(t *testing.T) {
	t.Setenv("APP_ENV", "local")
	t.Setenv("APP_KEY", "")
	t.Setenv("INERTIA_SSR_TIMEOUT", "0s")
	if _, err := Load(); err == nil || !strings.Contains(err.Error(), "INERTIA_SSR_TIMEOUT") {
		t.Fatalf("want an INERTIA_SSR_TIMEOUT error, got %v", err)
	}
}
