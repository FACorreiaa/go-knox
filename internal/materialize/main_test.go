package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeFiles(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for p, c := range files {
		full := filepath.Join(root, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(c), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// fixtureRepo lays out a goknox-shaped tree (not a git repo, so every file is
// "uncommitted") with files the archives exclude.
func fixtureRepo(t *testing.T) string {
	root := t.TempDir()
	writeFiles(t, root, map[string]string{
		"templates/templ/go.mod":                     "module app\n",
		"templates/templ/README.md":                  "# app\n",
		"templates/templ/old.go":                     "package app\n",
		"templates/templ/views/pages/home.templ":     "package pages\n",
		"templates/templ/views/pages/home_templ.go":  "package pages\n",
		"templates/templ/node_modules/x/index.js":    "x\n",
		"templates/templ/tmp/main":                   "bin\n",
		"templates/templ/public/build/.gitkeep":      "",
		"templates/templ/public/build/manifest.json": "{}\n",
		"templates/templ/.env":                       "SECRET=1\n",
		"overlays/ui/x/.goknox-remove":               "views/pages\nold.go\n",
		"overlays/ui/x/web/page.go":                  "package web\n\nimport \"app/services\"\n",
		"overlays/ui/x/node_modules/y/index.js":      "y\n",
		"templates/templ/Caddyfile":                  "caddy\n",
		"templates/templ/docs/deploy.md":             "deploy\n",
		".git/HEAD":                                  "ref: refs/heads/main\n",
		"internal/generate/generate.go":              "package generate\n",
	})
	return root
}

func exists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

func TestMaterialize(t *testing.T) {
	root := fixtureRepo(t)
	out := filepath.Join(t.TempDir(), "build", "x")
	// A previous output: it carries the marker, so it may be replaced.
	writeFiles(t, out, map[string]string{"stale.go": "package stale\n", marker: ""})

	if err := materialize(root, "x", out); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(out, "web", "page.go"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), `"app/services"`) {
		t.Errorf("module app must be kept: %s", b)
	}
	for _, p := range []string{marker, "go.mod", "README.md", "public/build/.gitkeep", "Caddyfile", "docs/deploy.md"} {
		if !exists(filepath.Join(out, filepath.FromSlash(p))) {
			t.Errorf("%s missing", p)
		}
	}
	for _, p := range []string{"stale.go", "old.go", "views/pages", ".goknox-remove", "node_modules",
		"tmp", "public/build/manifest.json", ".env"} {
		if exists(filepath.Join(out, filepath.FromSlash(p))) {
			t.Errorf("%s should not be in the output", p)
		}
	}
}

func TestMaterializeMissingOverlay(t *testing.T) {
	root := fixtureRepo(t)
	out := filepath.Join(t.TempDir(), "out")
	writeFiles(t, out, map[string]string{"keep": "k", marker: ""})
	err := materialize(root, "inertia", out)
	if err == nil || !strings.Contains(err.Error(), "overlay "+filepath.Join(root, "overlays", "ui", "inertia")+" not found") {
		t.Fatalf("got %v", err)
	}
	if !exists(filepath.Join(out, "keep")) {
		t.Error("out removed although nothing was generated")
	}
}

func TestMaterializeTemplNeedsNoUIOverlay(t *testing.T) {
	root := fixtureRepo(t)
	out := filepath.Join(t.TempDir(), "out")
	if err := materialize(root, "templ", out); err != nil {
		t.Fatal(err)
	}
	if !exists(filepath.Join(out, "old.go")) || exists(filepath.Join(out, "web")) {
		t.Error("templ must be the base only")
	}
}

func TestMaterializeRefusesDangerousOut(t *testing.T) {
	root := fixtureRepo(t)
	t.Chdir(root)
	outside := filepath.Join(t.TempDir(), "precious")
	writeFiles(t, outside, map[string]string{"keep.txt": "mine\n"})
	notDir := filepath.Join(t.TempDir(), "file")
	writeFiles(t, filepath.Dir(notDir), map[string]string{"file": "x"})
	for _, out := range []string{"", ".", root, filepath.Dir(root), filepath.Join(root, "overlays"),
		filepath.Join(root, "templates", "templ", "x"), filepath.Join(root, "overlays", "ui", "x", "y"),
		"templates", ".git", "internal", "internal/generate", "cmd", "build", "build/../internal",
		outside, notDir} {
		if err := materialize(root, "x", out); err == nil {
			t.Errorf("out %q accepted", out)
		}
	}
	for _, ui := range []string{"", "..", "a/b"} {
		if err := materialize(root, ui, filepath.Join(t.TempDir(), "o")); err == nil {
			t.Errorf("ui %q accepted", ui)
		}
	}
	for _, p := range []string{"overlays/ui/x/web/page.go", "templates/templ/go.mod", ".git/HEAD",
		"internal/generate/generate.go"} {
		if !exists(filepath.Join(root, filepath.FromSlash(p))) {
			t.Errorf("source tree damaged: %s gone", p)
		}
	}
	if !exists(filepath.Join(outside, "keep.txt")) {
		t.Error("unmarked directory outside the repo removed")
	}
}

// make inertia-ref: build/<ui> inside the repo, fresh and then over the
// previous output; an empty existing directory is fine too.
func TestMaterializeIntoBuildTwice(t *testing.T) {
	root := fixtureRepo(t)
	t.Chdir(root)
	for i := 0; i < 2; i++ {
		if err := materialize(root, "x", "build/x"); err != nil {
			t.Fatalf("run %d: %v", i+1, err)
		}
		if !exists(filepath.Join(root, "build", "x", marker)) || !exists(filepath.Join(root, "build", "x", "web", "page.go")) {
			t.Fatalf("run %d: output incomplete", i+1)
		}
	}
	if ents, _ := os.ReadDir(filepath.Join(root, "build")); len(ents) != 1 {
		t.Errorf("build/ holds leftovers: %v", ents)
	}
	empty := filepath.Join(root, "build", "empty")
	if err := os.Mkdir(empty, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := materialize(root, "x", empty); err != nil {
		t.Fatal(err)
	}
}

// A failed generation keeps the last good tree.
func TestMaterializeFailureKeepsPreviousOutput(t *testing.T) {
	root := fixtureRepo(t)
	out := filepath.Join(t.TempDir(), "out")
	if err := materialize(root, "x", out); err != nil {
		t.Fatal(err)
	}
	writeFiles(t, root, map[string]string{"overlays/ui/x/.goknox-remove": "views/nope\n"})
	if err := materialize(root, "x", out); err == nil || !strings.Contains(err.Error(), "remove views/nope: not found") {
		t.Fatalf("got %v", err)
	}
	if !exists(filepath.Join(out, "web", "page.go")) || !exists(filepath.Join(out, marker)) {
		t.Error("previous output lost")
	}
	if ents, _ := os.ReadDir(filepath.Dir(out)); len(ents) != 1 {
		t.Errorf("temp dir left behind: %v", ents)
	}
}

func TestMaterializePassesSSRAndPWA(t *testing.T) {
	root := fixtureRepo(t)
	writeFiles(t, root, map[string]string{
		"overlays/ui/inertia/ui.txt":           "ui\n",
		"overlays/ssr/ssr.txt":                 "ssr\n",
		"overlays/pwa/shared/pwa-shared.txt":   "shared\n",
		"overlays/pwa/inertia/pwa-inertia.txt": "inertia\n",
	})
	out := filepath.Join(t.TempDir(), "build", "i")
	if err := materializeFlags(root, "inertia", out, true, true); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"ui.txt", "ssr.txt", "pwa-shared.txt", "pwa-inertia.txt"} {
		if !exists(filepath.Join(out, p)) {
			t.Errorf("%s missing", p)
		}
	}
	// -ssr needs the inertia ui.
	err := materializeFlags(root, "templ", filepath.Join(t.TempDir(), "o"), true, false)
	if err == nil || !strings.Contains(err.Error(), "--ssr needs --ui inertia") {
		t.Errorf("-ssr with templ: got %v", err)
	}
}

func TestMaterializeMissingSSRAndPWAOverlays(t *testing.T) {
	root := fixtureRepo(t)
	writeFiles(t, root, map[string]string{"overlays/ui/inertia/ui.txt": "ui\n", "overlays/pwa/shared/s.txt": "s\n"})
	for _, tc := range []struct {
		ui       string
		ssr, pwa bool
		want     string
	}{
		{"inertia", true, false, filepath.Join("overlays", "ssr")},
		{"inertia", false, true, filepath.Join("overlays", "pwa", "inertia")},
		{"templ", false, true, filepath.Join("overlays", "pwa", "templ")},
	} {
		err := materializeFlags(root, tc.ui, filepath.Join(t.TempDir(), "o"), tc.ssr, tc.pwa)
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%+v: got %v", tc, err)
		}
	}
}
