package generate

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/FACorreiaa/go-knox/internal/assets"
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
		"pwa/shared/Caddyfile":       "caddy\n",
		"ui/other/Nope":              "no\n",
		"pwa/templ/deploy/README.md": "deploy\n",
	})
	target := filepath.Join(t.TempDir(), "shop")
	var out bytes.Buffer
	if err := runFrom(Options{Dir: target, Module: "example.com/shop", PWA: true}, templ, overlays, &out); err != nil {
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
		t.Error("another ui's overlay copied")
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

// Finding 1: `goknox new .` from inside an empty directory. The target is the
// shell's cwd, so it must be filled in place, never removed or renamed.
func TestRunIntoCurrentEmptyDir(t *testing.T) {
	parent := t.TempDir()
	target := filepath.Join(parent, "shop")
	if err := os.Mkdir(target, 0o750); err != nil {
		t.Fatal(err)
	}
	t.Chdir(target)
	templ := archive(t, map[string]string{"go.mod": "module app\n", "x/x.go": "package x\n", "Caddyfile": "c\n"})
	var out bytes.Buffer
	if err := runFrom(Options{Dir: "."}, templ, archive(t, map[string]string{"ui/x/Nope": "n\n"}), &out); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(target, "go.mod"))
	if err != nil || string(b) != "module shop\n" {
		t.Fatalf("go.mod = %q, %v", b, err)
	}
	for _, p := range []string{"x/x.go", "Caddyfile"} {
		if _, err := os.Stat(filepath.Join(target, p)); err != nil {
			t.Error(err)
		}
	}
	if fi, _ := os.Stat(target); fi.Mode().Perm() != 0o750 {
		t.Errorf("target mode changed to %v", fi.Mode().Perm())
	}
	if sib, _ := os.ReadDir(parent); len(sib) != 1 {
		t.Fatalf("temp dir left behind: %v", sib)
	}
	if strings.Contains(out.String(), "cd .\n") {
		t.Errorf("next steps tell the user to cd into the cwd: %q", out.String())
	}
}

// A failure after extraction into an existing empty dir leaves it empty.
func TestRunIntoEmptyDirFailureLeavesItEmpty(t *testing.T) {
	parent := t.TempDir()
	target := filepath.Join(parent, "shop")
	if err := os.Mkdir(target, 0o755); err != nil {
		t.Fatal(err)
	}
	templ := archive(t, map[string]string{"go.mod": "module app\n"})
	// PWA applies overlays; a plain templ app opens no overlay at all.
	if err := runFrom(Options{Dir: target, PWA: true}, templ, []byte("not a gzip"), &bytes.Buffer{}); err == nil {
		t.Fatal("want error from a broken overlay archive")
	}
	if ents, _ := os.ReadDir(target); len(ents) != 0 {
		t.Fatalf("target not left empty: %v", ents)
	}
	if sib, _ := os.ReadDir(parent); len(sib) != 1 {
		t.Fatalf("temp dir left behind: %v", sib)
	}
}

// Generates from the embedded archives (so it also fails on stale archives;
// run make pack) and checks every place the app's identity is written.
func TestRunRealAssets(t *testing.T) {
	for _, ui := range []string{"templ", "inertia"} {
		t.Run(ui, func(t *testing.T) { testRunRealAssets(t, ui) })
	}
}

func testRunRealAssets(t *testing.T, ui string) {
	target := filepath.Join(t.TempDir(), "shop")
	o := Options{Dir: target, Module: "example.com/shop", AppName: `My "Shop"`, UI: ui}
	if err := runFrom(o, assets.Templ, assets.Overlays, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	read := func(p string) string {
		t.Helper()
		b, err := os.ReadFile(filepath.Join(target, filepath.FromSlash(p)))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}

	err := filepath.WalkDir(target, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || !(strings.HasSuffix(p, ".go") || strings.HasSuffix(p, ".templ")) {
			return err
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		for i, l := range strings.Split(string(b), "\n") {
			if strings.Contains(l, `"app/`) {
				t.Errorf("%s:%d still references the app module: %s", p, i+1, l)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	if gm := read("go.mod"); !strings.HasPrefix(gm, "module example.com/shop\n") {
		t.Errorf("go.mod starts %q", gm[:min(len(gm), 40)])
	}
	for _, p := range []string{"package.json", "package-lock.json"} {
		var pkg struct {
			Name     string
			Packages map[string]struct{ Name string }
		}
		if err := json.Unmarshal([]byte(read(p)), &pkg); err != nil {
			t.Fatalf("%s: %v", p, err)
		}
		if pkg.Name != "my-shop" {
			t.Errorf("%s name = %q, want my-shop", p, pkg.Name)
		}
		if root, ok := pkg.Packages[""]; p == "package-lock.json" && (!ok || root.Name != "my-shop") {
			t.Errorf(`%s packages[""].name = %q, want my-shop`, p, root.Name)
		}
	}
	if env := read(".env.example"); !strings.Contains(env, "\nAPP_NAME='My \"Shop\"'\n") && !strings.HasPrefix(env, "APP_NAME='My \"Shop\"'\n") {
		t.Errorf(".env.example APP_NAME line wrong:\n%s", env)
	}
	if a := read("AGENTS.md"); strings.Contains(a, "Module name is `app`") {
		t.Error("AGENTS.md still says the module name is app")
	}
	if r := read("README.md"); !strings.HasPrefix(r, "# My \"Shop\"\n") {
		t.Errorf("README.md title: %q", strings.SplitN(r, "\n", 2)[0])
	}
	if c := read("compose.yaml"); regexp.MustCompile(`(?m)^\s*image:\s*app\s*$`).MatchString(c) {
		t.Error("compose.yaml pins a fixed image: app tag")
	}
	// Caddy and the deploy guide come from the base, for every UI.
	for _, p := range []string{"Caddyfile", "compose.caddy.yaml", "caddy/tls.caddy", "caddy/cloudflare.caddy", "deploy/certs/.gitkeep", "docs/deploy.md"} {
		if _, err := os.Stat(filepath.Join(target, filepath.FromSlash(p))); err != nil {
			t.Errorf("%s missing: %v", p, err)
		}
	}
	if _, err := os.Stat(filepath.Join(target, "deploy", "README.md")); err == nil {
		t.Error("deploy/README.md should be docs/deploy.md now")
	}

	// Each UI's own entry point, and none of the other's.
	has := func(p string) bool {
		_, err := os.Stat(filepath.Join(target, filepath.FromSlash(p)))
		return err == nil
	}
	want, gone := []string{"views/pages", "resources/js/app.ts"}, []string{"views/app.html", "resources/js/app.tsx"}
	if ui == "inertia" {
		want, gone = gone, want
	}
	for _, p := range want {
		if !has(p) {
			t.Errorf("%s missing", p)
		}
	}
	for _, p := range append(gone, ".goknox-remove") {
		if has(p) {
			t.Errorf("%s should not be generated", p)
		}
	}
}

// --ssr adds the SSR overlay on top of the Inertia one; without it none of
// the overlay's files are generated.
func TestRunRealAssetsSSR(t *testing.T) {
	gen := func(t *testing.T, ssr bool) string {
		t.Helper()
		target := filepath.Join(t.TempDir(), "shop")
		o := Options{Dir: target, Module: "example.com/shop", AppName: "Shop", UI: "inertia", SSR: ssr}
		if err := runFrom(o, assets.Templ, assets.Overlays, &bytes.Buffer{}); err != nil {
			t.Fatal(err)
		}
		return target
	}
	read := func(t *testing.T, target, p string) string {
		t.Helper()
		b, err := os.ReadFile(filepath.Join(target, filepath.FromSlash(p)))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	has := func(target, p string) bool {
		_, err := os.Stat(filepath.Join(target, filepath.FromSlash(p)))
		return err == nil
	}

	t.Run("ssr", func(t *testing.T) {
		target := gen(t, true)
		for _, p := range []string{"resources/js/ssr.tsx", "Dockerfile.ssr", "compose.ssr.yaml", "docs/ssr.md"} {
			if !has(target, p) {
				t.Errorf("%s missing", p)
			}
		}
		if ui := read(t, target, "config/ui.go"); !strings.Contains(ui, "INERTIA_SSR_URL") {
			t.Error("config/ui.go lacks INERTIA_SSR_URL")
		}
		if s := read(t, target, "services/ssr.go"); !strings.Contains(s, "gonertia.WithSSR(") {
			t.Error("services/ssr.go does not turn SSR on")
		}
		st, err := os.Stat(filepath.Join(target, "scripts", "ssr-dev.sh"))
		if err != nil {
			t.Fatal(err)
		}
		if st.Mode().Perm()&0o100 == 0 {
			t.Errorf("scripts/ssr-dev.sh mode %v, want executable", st.Mode().Perm())
		}
	})

	t.Run("no ssr", func(t *testing.T) {
		target := gen(t, false)
		if ui := read(t, target, "config/ui.go"); strings.Contains(ui, "INERTIA_SSR_URL") {
			t.Error("config/ui.go has INERTIA_SSR_URL without --ssr")
		}
		for _, p := range []string{"Dockerfile.ssr", "compose.ssr.yaml", "docs/ssr.md", "resources/js/ssr.tsx", "scripts/ssr-dev.sh"} {
			if has(target, p) {
				t.Errorf("%s generated without --ssr", p)
			}
		}
	})
}

// --pwa adds the browser side on top of the server side: head tags in the
// layout of either UI, and the PWA routes only with the flag.
func TestRunRealAssetsPWA(t *testing.T) {
	gen := func(t *testing.T, ui string, pwa bool) string {
		t.Helper()
		target := filepath.Join(t.TempDir(), "shop")
		o := Options{Dir: target, Module: "example.com/shop", AppName: "Shop", UI: ui, PWA: pwa}
		if err := runFrom(o, assets.Templ, assets.Overlays, &bytes.Buffer{}); err != nil {
			t.Fatal(err)
		}
		return target
	}
	read := func(t *testing.T, target, p string) string {
		t.Helper()
		b, err := os.ReadFile(filepath.Join(target, filepath.FromSlash(p)))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	has := func(target, p string) bool {
		_, err := os.Stat(filepath.Join(target, filepath.FromSlash(p)))
		return err == nil
	}

	t.Run("templ pwa", func(t *testing.T) {
		target := gen(t, "templ", true)
		if s := read(t, target, "views/layouts/head_extras.templ"); !strings.Contains(s, `rel="manifest"`) {
			t.Error("views/layouts/head_extras.templ lacks rel=\"manifest\"")
		}
		if s := read(t, target, "routes/pwa.go"); !strings.Contains(s, "/sw.js") {
			t.Error("routes/pwa.go lacks /sw.js")
		}
		if s := read(t, target, "resources/js/pwa.ts"); !strings.Contains(s, "/sw.js") {
			t.Error("resources/js/pwa.ts does not register /sw.js")
		}
		if has(target, "views/head_extras.html") {
			t.Error("views/head_extras.html generated for templ")
		}
	})

	t.Run("inertia pwa", func(t *testing.T) {
		target := gen(t, "inertia", true)
		if s := read(t, target, "views/head_extras.html"); !strings.Contains(s, `rel="manifest"`) {
			t.Error("views/head_extras.html lacks rel=\"manifest\"")
		}
		if has(target, "views/layouts") {
			t.Error("views/layouts generated for inertia")
		}
	})

	t.Run("no pwa", func(t *testing.T) {
		for _, ui := range []string{"templ", "inertia"} {
			target := gen(t, ui, false)
			if s := read(t, target, "routes/pwa.go"); strings.Contains(s, "/sw.js") {
				t.Errorf("%s: routes/pwa.go has /sw.js without --pwa", ui)
			}
			head := "views/layouts/head_extras.templ"
			if ui == "inertia" {
				head = "views/head_extras.html"
			}
			if s := read(t, target, head); strings.Contains(s, `rel="manifest"`) {
				t.Errorf("%s: %s has a manifest link without --pwa", ui, head)
			}
			if has(target, "docs/pwa.md") {
				t.Errorf("%s: docs/pwa.md generated without --pwa", ui)
			}
		}
	})
}

// moveEntries rolls back what it already moved when a later rename fails.
func TestMoveEntriesRollsBack(t *testing.T) {
	src := writeTree(t, map[string]string{"a": "a", "b/x": "x"})
	dst := writeTree(t, map[string]string{"b/keep": "occupied"}) // non-empty dir: rename of b fails
	if err := moveEntries(src, dst); err == nil {
		t.Fatal("want an error renaming onto a non-empty directory")
	}
	if _, err := os.Stat(filepath.Join(dst, "a")); !os.IsNotExist(err) {
		t.Errorf("a was not rolled back: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dst, "b", "keep")); err != nil {
		t.Errorf("pre-existing entry touched: %v", err)
	}
}

// devOpts are options for a ui overlay that CheckUI does not accept, such as
// the fixture overlay "x" (as the materialise tool uses them): the UI check is
// bypassed.
func devOpts(dir, ui string) Options {
	return Options{Dir: dir, Module: "example.com/shop", UI: ui, devUI: true}
}

func readFile(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestOverlayPrefixes(t *testing.T) {
	for _, tc := range []struct {
		ui       string
		ssr, pwa bool
		want     []string
	}{
		{"templ", false, false, nil},
		{"inertia", false, false, []string{"ui/inertia/"}},
		{"templ", false, true, []string{"pwa/shared/", "pwa/templ/"}},
		{"inertia", true, true, []string{"ui/inertia/", "ssr/", "pwa/shared/", "pwa/inertia/"}},
		{"inertia", true, false, []string{"ui/inertia/", "ssr/"}},
	} {
		got := overlayPrefixes(Options{UI: tc.ui, SSR: tc.ssr, PWA: tc.pwa})
		if strings.Join(got, " ") != strings.Join(tc.want, " ") {
			t.Errorf("ui %s ssr %v pwa %v: got %q, want %q", tc.ui, tc.ssr, tc.pwa, got, tc.want)
		}
	}
}

func TestOverlayOrderLaterWins(t *testing.T) {
	templ := archive(t, map[string]string{
		"go.mod":    "module app\n",
		"README.md": "base readme\n",
		"a.go":      "package app\n\n// base\n",
	})
	overlays := archive(t, map[string]string{
		"ui/x/README.md":       "ui readme\n",
		"ui/x/a.go":            "package app\n\n// ui\n",
		"pwa/shared/README.md": "pwa readme\n",
	})
	target := filepath.Join(t.TempDir(), "shop")
	o := devOpts(target, "x")
	o.PWA = true
	if err := runFrom(o, templ, overlays, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, filepath.Join(target, "README.md")); got != "pwa readme\n" {
		t.Errorf("README.md = %q, want pwa/shared's", got)
	}
	if got := readFile(t, filepath.Join(target, "a.go")); got != "package app\n\n// ui\n" {
		t.Errorf("a.go = %q, want ui's", got)
	}
}

func TestOverlayRemoveManifest(t *testing.T) {
	templ := archive(t, map[string]string{
		"go.mod":              "module app\n",
		"old.go":              "package app\n",
		"keep.go":             "package app\n",
		"views/pages/home.go": "package pages\n",
		"views/mail/mail.go":  "package mail\n",
	})
	t.Run("removes", func(t *testing.T) {
		overlays := archive(t, map[string]string{
			"ui/x/.goknox-remove": "# templ-only files\nviews/pages\n\n  old.go   # trailing comment\n",
			"ui/x/new.go":         "package app\n",
		})
		target := filepath.Join(t.TempDir(), "shop")
		if err := runFrom(devOpts(target, "x"), templ, overlays, &bytes.Buffer{}); err != nil {
			t.Fatal(err)
		}
		for _, p := range []string{"views/pages", "old.go", ".goknox-remove"} {
			if _, err := os.Stat(filepath.Join(target, filepath.FromSlash(p))); !os.IsNotExist(err) {
				t.Errorf("%s: want removed/absent, got %v", p, err)
			}
		}
		for _, p := range []string{"keep.go", "new.go", "views/mail/mail.go"} {
			if _, err := os.Stat(filepath.Join(target, filepath.FromSlash(p))); err != nil {
				t.Errorf("%s: %v", p, err)
			}
		}
	})
	for _, tc := range []struct{ name, manifest, want string }{
		{"missing", "views/nope\n", "overlay ui/x: remove views/nope: not found"},
		{"escape", "../x\n", "overlay ui/x: remove ../x: unsafe path"},
		{"absolute", "/etc\n", "overlay ui/x: remove /etc: unsafe path"},
		{"dot", "./\n", "overlay ui/x: remove ./: unsafe path"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			overlays := archive(t, map[string]string{"ui/x/.goknox-remove": tc.manifest})
			parent := t.TempDir()
			target := filepath.Join(parent, "shop")
			err := runFrom(devOpts(target, "x"), templ, overlays, &bytes.Buffer{})
			if err == nil || err.Error() != tc.want {
				t.Fatalf("got %v, want %q", err, tc.want)
			}
			if sib, _ := os.ReadDir(parent); len(sib) != 0 {
				t.Fatalf("left behind: %v", sib)
			}
		})
	}
}

func TestRewriteAfterOverlays(t *testing.T) {
	templ := archive(t, map[string]string{"go.mod": "module app\n"})
	overlays := archive(t, map[string]string{
		"ui/x/web/page.go":   "package web\n\nimport (\n\t\"app/services\"\n)\n",
		"ui/x/views/m.templ": "package views\n\nimport \"app/models\"\n",
		"ui/x/package.json":  "{\n  \"name\": \"app\"\n}\n",
		"pwa/shared/x.go":    "package x\n\nimport \"app\"\n",
	})
	target := filepath.Join(t.TempDir(), "shop")
	o := devOpts(target, "x")
	o.PWA = true
	if err := runFrom(o, templ, overlays, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	for p, want := range map[string]string{
		"web/page.go":   `"example.com/shop/services"`,
		"views/m.templ": `"example.com/shop/models"`,
		"x.go":          `import "example.com/shop"`,
		"package.json":  `"name": "shop"`,
	} {
		if got := readFile(t, filepath.Join(target, filepath.FromSlash(p))); !strings.Contains(got, want) {
			t.Errorf("%s = %q, want it to contain %s", p, got, want)
		}
	}
}

// The dev UI bypass still requires the UI to be a single path segment.
func TestDevUIMustBeSegment(t *testing.T) {
	for _, ui := range []string{"a/b", "..", "."} {
		o := devOpts(filepath.Join(t.TempDir(), "shop"), ui)
		if err := o.Validate(); err == nil {
			t.Errorf("ui %q accepted", ui)
		}
	}
	o := Options{Dir: filepath.Join(t.TempDir(), "shop"), UI: "vue"}
	if err := o.Validate(); err == nil || !strings.Contains(err.Error(), "unknown ui") {
		t.Errorf("CheckUI must still gate an unknown ui without the bypass: %v", err)
	}
}

// docs/deploy.md is the host contract every app ships: it must name only
// things the generated app has, for every UI and with --ssr.
func TestDeployGuideNamesRealThings(t *testing.T) {
	for _, tc := range []struct {
		name string
		o    Options
	}{
		{"templ", Options{UI: "templ"}},
		{"inertia", Options{UI: "inertia"}},
		{"inertia-ssr", Options{UI: "inertia", SSR: true}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			target := filepath.Join(t.TempDir(), "shop")
			o := tc.o
			o.Dir, o.Module, o.AppName = target, "example.com/shop", "Shop"
			if err := runFrom(o, assets.Templ, assets.Overlays, &bytes.Buffer{}); err != nil {
				t.Fatal(err)
			}
			read := func(p string) string {
				b, err := os.ReadFile(filepath.Join(target, filepath.FromSlash(p)))
				if err != nil {
					t.Fatal(err)
				}
				return string(b)
			}
			guide := read("docs/deploy.md")

			for _, s := range []string{
				"## What any host must provide",
				"## Example: one machine with compose, Caddy and Cloudflare",
				"queue:work", "migrate", "/up", "LISTEN", "PgBouncer",
				"APP_KEY", "APP_URL", "DATABASE_URL", "TRUSTED_PROXIES", "INERTIA_SSR_URL",
				"compose.caddy.yaml",
				"If the project has `compose.ssr.yaml`",
			} {
				if !strings.Contains(guide, s) {
					t.Errorf("docs/deploy.md lacks %q", s)
				}
			}
			for _, s := range []string{"Hetzner CX", "phase 4", "nginx", "k8s", "Cloudflare Containers"} {
				if strings.Contains(guide, s) {
					t.Errorf("docs/deploy.md still mentions %q", s)
				}
			}

			// Where an env var may be defined in the generated app.
			var known strings.Builder
			known.WriteString(read(".env.example"))
			for _, glob := range []string{"config/*.go", "compose*.yaml"} {
				ms, err := filepath.Glob(filepath.Join(target, glob))
				if err != nil {
					t.Fatal(err)
				}
				for _, m := range ms {
					b, err := os.ReadFile(m)
					if err != nil {
						t.Fatal(err)
					}
					known.Write(b)
				}
			}
			allowed := map[string]bool{
				// The guide says never to set these DBOS overrides.
				"DBOS__APPVERSION": true,
				"DBOS__VMID":       true,
				// A Postgres command, not a variable.
				"LISTEN": true,
			}
			if !tc.o.SSR {
				// Named only under "If the project has compose.ssr.yaml";
				// the inertia-ssr case checks them for real.
				allowed["INERTIA_SSR_URL"] = true
				allowed["INERTIA_SSR_TIMEOUT"] = true
			}
			for _, m := range regexp.MustCompile("`([A-Z][A-Z0-9_]{2,})`").FindAllStringSubmatch(guide, -1) {
				if v := m[1]; !allowed[v] && !strings.Contains(known.String(), v) {
					t.Errorf("docs/deploy.md names %s, which the app does not define", v)
				}
			}
			for _, m := range regexp.MustCompile("`(compose[.a-z]*\\.yaml)`").FindAllStringSubmatch(guide, -1) {
				f := m[1]
				if f == "compose.override.yaml" || (f == "compose.ssr.yaml" && !tc.o.SSR) {
					continue // one the user writes; and the conditional SSR file
				}
				if _, err := os.Stat(filepath.Join(target, f)); err != nil {
					t.Errorf("docs/deploy.md names %s, which the app does not have", f)
				}
			}
		})
	}
}

// Nothing in a generated app may point at what phase 4 removed: the deploy
// overlay's deploy/README.md, the proxy overlay, or promises of a phase 4.
func TestGeneratedAppHasNoStaleDeployReferences(t *testing.T) {
	for _, o := range []Options{
		{UI: "templ"},
		{UI: "templ", PWA: true},
		{UI: "inertia"},
		{UI: "inertia", SSR: true, PWA: true},
	} {
		t.Run(fmt.Sprintf("%s-ssr=%v-pwa=%v", o.UI, o.SSR, o.PWA), func(t *testing.T) {
			target := filepath.Join(t.TempDir(), "shop")
			o.Dir, o.Module, o.AppName = target, "example.com/shop", "Shop"
			if err := runFrom(o, assets.Templ, assets.Overlays, &bytes.Buffer{}); err != nil {
				t.Fatal(err)
			}
			err := filepath.WalkDir(target, func(p string, d os.DirEntry, err error) error {
				if err != nil || d.IsDir() {
					return err
				}
				b, err := os.ReadFile(p)
				if err != nil {
					return err
				}
				if bytes.IndexByte(b, 0) >= 0 {
					return nil // binary (icons)
				}
				for _, s := range []string{"deploy/README.md", "phase 4", "Caddy overlay", "proxy overlay", "--deploy", "--proxy"} {
					if bytes.Contains(b, []byte(s)) {
						rel, _ := filepath.Rel(target, p)
						t.Errorf("%s mentions %q", rel, s)
					}
				}
				return nil
			})
			if err != nil {
				t.Fatal(err)
			}
		})
	}
}
