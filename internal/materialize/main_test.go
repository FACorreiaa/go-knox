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
		"overlays/proxy/caddy/Caddyfile":             "caddy\n",
		"overlays/deploy/hetzner/deploy/README.md":   "deploy\n",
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
	writeFiles(t, out, map[string]string{"stale.go": "package stale\n"})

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
	for _, p := range []string{"go.mod", "README.md", "public/build/.gitkeep", "Caddyfile", "deploy/README.md"} {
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
	writeFiles(t, out, map[string]string{"keep": "k"})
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
		t.Error("templ must be the base plus proxy and deploy only")
	}
}

func TestMaterializeRefusesDangerousOut(t *testing.T) {
	root := fixtureRepo(t)
	t.Chdir(root)
	for _, out := range []string{"", ".", root, filepath.Dir(root), filepath.Join(root, "overlays"),
		filepath.Join(root, "templates", "templ", "x"), filepath.Join(root, "overlays", "ui", "x", "y")} {
		if err := materialize(root, "x", out); err == nil {
			t.Errorf("out %q accepted", out)
		}
	}
	for _, ui := range []string{"", "..", "a/b"} {
		if err := materialize(root, ui, filepath.Join(t.TempDir(), "o")); err == nil {
			t.Errorf("ui %q accepted", ui)
		}
	}
	if !exists(filepath.Join(root, "overlays", "ui", "x", "web", "page.go")) {
		t.Fatal("source tree damaged")
	}
}
