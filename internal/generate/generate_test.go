package generate

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/FACorreiaa/go-knox/internal/pack"
)

func writeTree(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for p, c := range files {
		full := filepath.Join(root, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(c), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func archive(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := pack.Pack(writeTree(t, files), &buf, func(string, bool) bool { return false }); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestRunRefusesNonEmpty(t *testing.T) {
	target := filepath.Join(t.TempDir(), "shop")
	if err := os.MkdirAll(target, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(target, "keep.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	templ := archive(t, map[string]string{"go.mod": "module app\n"})
	err := runFrom(Options{Dir: target}, templ, archive(t, map[string]string{".keep": ""}), &bytes.Buffer{})
	want := `target "` + target + `" exists and is not empty`
	if err == nil || err.Error() != want {
		t.Fatalf("got %v, want %q", err, want)
	}
	ents, _ := os.ReadDir(target)
	if len(ents) != 1 || ents[0].Name() != "keep.txt" {
		t.Fatalf("target modified: %v", ents)
	}
	sib, _ := os.ReadDir(filepath.Dir(target))
	if len(sib) != 1 {
		t.Fatalf("temp dir left behind: %v", sib)
	}
}

func TestRunGenerates(t *testing.T) {
	templ := archive(t, map[string]string{
		"go.mod":       "module app\n\ngo 1.26\n",
		"main.go":      "package main\n\nimport \"app/x\"\n\nvar s = \"app/readme\"\n",
		"x/x.templ":    "package x\n\nimport (\n\t\"app/y\"\n)\n",
		".env.example": "A=1\nAPP_NAME=App\nB=2\n",
		"package.json": "{\n  \"name\": \"app\",\n  \"version\": \"1.0.0\"\n}\n",
	})
	overlays := archive(t, map[string]string{
		"proxy/caddy/Caddyfile":           "caddy\n",
		"proxy/other/Nope":                "no\n",
		"deploy/hetzner/deploy/README.md": "deploy\n",
	})
	target := filepath.Join(t.TempDir(), "shop")
	var out bytes.Buffer
	if err := runFrom(Options{Dir: target, Module: "example.com/shop"}, templ, overlays, &out); err != nil {
		t.Fatal(err)
	}
	read := func(p string) string {
		b, err := os.ReadFile(filepath.Join(target, p))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	if got := read("go.mod"); got != "module example.com/shop\n\ngo 1.26\n" {
		t.Errorf("go.mod: %q", got)
	}
	if got := read("main.go"); got != "package main\n\nimport \"example.com/shop/x\"\n\nvar s = \"app/readme\"\n" {
		t.Errorf("main.go: %q", got)
	}
	if got := read("x/x.templ"); !strings.Contains(got, `"example.com/shop/y"`) {
		t.Errorf("templ: %q", got)
	}
	if got := read(".env.example"); got != "A=1\nAPP_NAME=shop\nB=2\n" {
		t.Errorf(".env.example: %q", got)
	}
	if got := read("package.json"); got != "{\n  \"name\": \"shop\",\n  \"version\": \"1.0.0\"\n}\n" {
		t.Errorf("package.json: %q", got)
	}
	if read("Caddyfile") != "caddy\n" || read("deploy/README.md") != "deploy\n" {
		t.Error("overlay missing")
	}
	if _, err := os.Stat(filepath.Join(target, "Nope")); err == nil {
		t.Error("other proxy overlay copied")
	}
	if !strings.Contains(out.String(), "cd "+target) || !strings.Contains(out.String(), "npm run dev") {
		t.Errorf("next steps: %q", out.String())
	}
}

func TestRunIntoEmptyDir(t *testing.T) {
	target := filepath.Join(t.TempDir(), "shop")
	os.MkdirAll(target, 0o755)
	templ := archive(t, map[string]string{"go.mod": "module app\n"})
	if err := runFrom(Options{Dir: target}, templ, archive(t, map[string]string{".keep": ""}), &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(target, "go.mod")); err != nil {
		t.Fatal(err)
	}
}

func TestExtractRejectsTraversal(t *testing.T) {
	tr := archive(t, map[string]string{"ok": "x"})
	_ = tr
	if _, ok := safeRel("../evil"); ok {
		t.Error("accepted ..")
	}
	if _, ok := safeRel("/abs"); ok {
		t.Error("accepted abs")
	}
}
