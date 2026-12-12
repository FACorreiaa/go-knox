package vite_test

import (
	"bytes"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"app/internal/vite"
)

func newLogger(buf *bytes.Buffer) *slog.Logger {
	return slog.New(slog.NewTextHandler(buf, nil))
}

func TestTagsHot(t *testing.T) {
	hot := filepath.Join(t.TempDir(), "hot")
	if err := os.WriteFile(hot, []byte("http://localhost:5173/\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	v := vite.New(hot, fstest.MapFS{}, newLogger(&bytes.Buffer{}))
	out := string(v.Tags("resources/js/app.ts", "resources/css/app.css"))
	for _, want := range []string{
		`<script type="module" src="http://localhost:5173/@vite/client"></script>`,
		`<script type="module" src="http://localhost:5173/resources/js/app.ts"></script>`,
		`<link rel="stylesheet" href="http://localhost:5173/resources/css/app.css">`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in %q", want, out)
		}
	}
	if strings.Contains(out, "5173//") {
		t.Errorf("double slash in %q", out)
	}
}

func TestTagsManifest(t *testing.T) {
	fsys := fstest.MapFS{"manifest.json": {Data: []byte(`{
		"resources/js/app.ts":{"file":"assets/app-abc.js","css":["assets/app-def.css"],"isEntry":true},
		"resources/css/app.css":{"file":"assets/style-123.css","isEntry":true}}`)}}
	var buf bytes.Buffer
	v := vite.New(filepath.Join(t.TempDir(), "hot"), fsys, newLogger(&buf))
	out := string(v.Tags("resources/js/app.ts", "resources/css/app.css", "nope.ts"))
	for _, want := range []string{
		`<link rel="stylesheet" href="/build/assets/app-def.css">`,
		`<script type="module" src="/build/assets/app-abc.js"></script>`,
		`<link rel="stylesheet" href="/build/assets/style-123.css">`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in %q", want, out)
		}
	}
	if strings.Contains(out, "script type=\"module\" src=\"/build/assets/style-123.css") {
		t.Errorf("css entry emitted as script: %q", out)
	}
	if strings.Contains(out, "nope.ts") {
		t.Errorf("missing entry emitted: %q", out)
	}
	if !strings.Contains(buf.String(), "nope.ts") {
		t.Errorf("no warning naming entry: %q", buf.String())
	}
}

func TestTagsEscapes(t *testing.T) {
	fsys := fstest.MapFS{"manifest.json": {Data: []byte(`{"a":{"file":"x\"><b>.js"}}`)}}
	v := vite.New(filepath.Join(t.TempDir(), "hot"), fsys, newLogger(&bytes.Buffer{}))
	if out := string(v.Tags("a")); strings.Contains(out, "<b>") {
		t.Errorf("unescaped: %q", out)
	}
}

func TestTagsMissing(t *testing.T) {
	var buf bytes.Buffer
	v := vite.New(filepath.Join(t.TempDir(), "hot"), fstest.MapFS{}, newLogger(&buf))
	for range 2 {
		if got := v.Tags("resources/js/app.ts"); got != "" {
			t.Fatalf("want empty, got %q", got)
		}
	}
	if n := strings.Count(buf.String(), "vite: no manifest and no hot file"); n != 1 {
		t.Fatalf("want 1 warning, got %d: %q", n, buf.String())
	}
}

func TestTagsNilFSAndLogger(t *testing.T) {
	v := vite.New("", nil, nil)
	if got := v.Tags("x"); got != "" {
		t.Fatalf("got %q", got)
	}
}

// A CSS file both imported by a JS entry and passed as its own entry is
// linked once.
func TestTagsDeduplicates(t *testing.T) {
	fsys := fstest.MapFS{"manifest.json": {Data: []byte(`{
		"resources/js/app.ts":{"file":"assets/app-abc.js","css":["assets/app-def.css"],"isEntry":true},
		"resources/css/app.css":{"file":"assets/app-def.css","isEntry":true}}`)}}
	v := vite.New(filepath.Join(t.TempDir(), "hot"), fsys, newLogger(&bytes.Buffer{}))
	out := string(v.Tags("resources/js/app.ts", "resources/css/app.css", "resources/js/app.ts"))
	if n := strings.Count(out, `href="/build/assets/app-def.css"`); n != 1 {
		t.Errorf("css linked %d times, want 1: %q", n, out)
	}
	if n := strings.Count(out, `src="/build/assets/app-abc.js"`); n != 1 {
		t.Errorf("js loaded %d times, want 1: %q", n, out)
	}
}

func TestTagsHotDeduplicates(t *testing.T) {
	hot := filepath.Join(t.TempDir(), "hot")
	if err := os.WriteFile(hot, []byte("http://localhost:5173"), 0o644); err != nil {
		t.Fatal(err)
	}
	v := vite.New(hot, fstest.MapFS{}, newLogger(&bytes.Buffer{}))
	out := string(v.Tags("resources/js/app.ts", "resources/js/app.ts"))
	if n := strings.Count(out, `src="http://localhost:5173/resources/js/app.ts"`); n != 1 {
		t.Errorf("entry loaded %d times, want 1: %q", n, out)
	}
}
