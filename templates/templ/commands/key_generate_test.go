package commands

import (
	"bytes"
	"context"
	"regexp"
	"strings"
	"testing"

	"app/config"
)

func TestKeyGeneratePrintsParsableKey(t *testing.T) {
	var out bytes.Buffer
	if err := (&KeyGenerate{Out: &out}).Run(context.Background(), nil); err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(`^APP_KEY=base64:[A-Za-z0-9+/=]{44}\n$`).MatchString(out.String()) {
		t.Fatalf("output %q", out.String())
	}
	key, err := config.ParseKey(strings.TrimPrefix(strings.TrimSpace(out.String()), "APP_KEY="))
	if err != nil || len(key) != 32 {
		t.Fatalf("ParseKey: %v len=%d", err, len(key))
	}
	var out2 bytes.Buffer
	_ = (&KeyGenerate{Out: &out2}).Run(context.Background(), nil)
	if out.String() == out2.String() {
		t.Fatal("two runs produced the same key")
	}
}
