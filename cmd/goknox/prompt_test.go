package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/iotest"

	"github.com/FACorreiaa/go-knox/internal/generate"
)

// runAccessible drives huhPrompter in accessible mode with one answer per
// line. huh reads each accessible prompt with a fresh bufio.Scanner, so the
// input is fed one byte at a time to keep later answers for later prompts.
func runAccessible(t *testing.T, opts *generate.Options, missing []string, lines ...string) (string, error) {
	t.Helper()
	in := iotest.OneByteReader(strings.NewReader(strings.Join(lines, "\n") + "\n"))
	var out bytes.Buffer
	err := huhPrompter{accessible: true}.prompt(opts, missing, in, &out)
	return out.String(), err
}

func defaults(dir string) generate.Options {
	return generate.Options{Dir: dir, UI: "templ"}
}

func TestHuhPrompterAll(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "shop")
	opts := defaults("")
	out, err := runAccessible(t, &opts, []string{"dir", "module", "name", "ui", "ssr", "pwa"},
		dir,       // dir
		"",        // module: keep the pre-fill
		"My Shop", // name
		"2",       // ui: inertia
		"n",       // ssr
		"n",       // pwa
		"y",       // confirm
	)
	if err != nil {
		t.Fatalf("prompt: %v\n%s", err, out)
	}
	want := generate.Options{Dir: dir, Module: "shop", AppName: "My Shop", UI: "inertia"}
	if opts != want {
		t.Fatalf("got %+v, want %+v", opts, want)
	}
	for _, s := range []string{
		"inertia",
		"Go module path [shop]", // module pre-fill shown
		"App name [shop]",       // name pre-fill shown
		"Create " + dir + "?",
		"module: shop", "name: My Shop", "ui: inertia", "ssr: no", "pwa: no",
	} {
		if !strings.Contains(out, s) {
			t.Errorf("output lacks %q:\n%s", s, out)
		}
	}
	// inertia ships: it is listed without a phase and accepted.
	// Phase 4 removed the proxy and deploy choices.
	for _, s := range []string{"phase 3", `ui "inertia"`, "Reverse proxy", "Deploy target", "nginx", "phase 4", "proxy:", "deploy:"} {
		if strings.Contains(out, s) {
			t.Errorf("output still has %q:\n%s", s, out)
		}
	}
}

func TestHuhPrompterOnlyMissing(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "shop")
	opts := defaults(dir)
	opts.Module = "example.com/shop"
	out, err := runAccessible(t, &opts, []string{"name"}, "", "y")
	if err != nil {
		t.Fatalf("prompt: %v\n%s", err, out)
	}
	if opts.AppName != "shop" || opts.Module != "example.com/shop" {
		t.Fatalf("got %+v", opts)
	}
	for _, s := range []string{"Go module path", "UI", "Target directory"} {
		if strings.Contains(out, s) {
			t.Errorf("asked for %q, which was given:\n%s", s, out)
		}
	}
	if !strings.Contains(out, "module: example.com/shop") {
		t.Errorf("summary lacks the given module:\n%s", out)
	}
}

func TestHuhPrompterValidatesModule(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "shop")
	opts := defaults(dir)
	out, err := runAccessible(t, &opts, []string{"module"}, "My App", "example.com/shop", "y")
	if err != nil {
		t.Fatalf("prompt: %v\n%s", err, out)
	}
	if opts.Module != "example.com/shop" {
		t.Fatalf("module = %q", opts.Module)
	}
	if !strings.Contains(out, `invalid module path "My App"`) {
		t.Errorf("output lacks the inline module error:\n%s", out)
	}
}

// A directory that is not empty is refused at the prompt, not after every
// other question and the confirm.
func TestHuhPrompterRejectsNonEmptyDir(t *testing.T) {
	root := t.TempDir()
	taken := filepath.Join(root, "taken")
	if err := os.MkdirAll(taken, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(taken, "go.mod"), []byte("module x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	fresh := filepath.Join(root, "shop")
	opts := generate.Options{UI: "templ", Module: "example.com/shop", AppName: "Shop"}
	out, err := runAccessible(t, &opts, []string{"dir"}, taken, fresh, "y")
	if err != nil {
		t.Fatalf("prompt: %v\n%s", err, out)
	}
	if opts.Dir != fresh {
		t.Fatalf("dir = %q, want %q", opts.Dir, fresh)
	}
	if !strings.Contains(out, "is not empty") {
		t.Errorf("output lacks the inline not-empty error:\n%s", out)
	}
}

func TestHuhPrompterValidatesName(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "shop")
	opts := defaults(dir)
	out, err := runAccessible(t, &opts, []string{"name"}, `Foo\`, "Foo", "y")
	if err != nil {
		t.Fatalf("prompt: %v\n%s", err, out)
	}
	if opts.AppName != "Foo" {
		t.Fatalf("name = %q", opts.AppName)
	}
	if !strings.Contains(out, `invalid app name`) {
		t.Errorf("output lacks the inline name error:\n%s", out)
	}
}

func TestHuhPrompterDeclined(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "shop")
	opts := defaults(dir)
	out, err := runAccessible(t, &opts, []string{"pwa"}, "", "n")
	if !errors.Is(err, errAborted) {
		t.Fatalf("err = %v, want errAborted\n%s", err, out)
	}
}

func TestHuhPrompterNoDir(t *testing.T) {
	opts := defaults("")
	// EOF at the directory prompt.
	var out bytes.Buffer
	err := huhPrompter{accessible: true}.prompt(&opts, []string{"dir", "module"}, strings.NewReader(""), &out)
	if !errors.Is(err, errAborted) {
		t.Fatalf("err = %v, want errAborted\n%s", err, out.String())
	}
}

// A blank module answer means "the directory name", so it must be checked as
// that name rather than waved through to fail after the confirm.
func TestHuhPrompterBlankModuleChecksDirName(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "My App")
	opts := defaults(dir)
	out, err := runAccessible(t, &opts, []string{"module"}, "", "example.com/app", "y")
	if err != nil {
		t.Fatalf("prompt: %v\n%s", err, out)
	}
	if opts.Module != "example.com/app" {
		t.Fatalf("module = %q", opts.Module)
	}
	if !strings.Contains(out, `invalid module path "My App"`) {
		t.Errorf("blank answer not checked against the dir name:\n%s", out)
	}
}

func TestHuhPrompterSSROnlyForInertia(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "shop")

	opts := defaults(dir)
	opts.UI = "templ"
	out, err := runAccessible(t, &opts, []string{"ssr", "pwa"}, "n", "y")
	if err != nil {
		t.Fatalf("templ: %v\n%s", err, out)
	}
	if opts.SSR || strings.Contains(strings.ToLower(out), "server-side") {
		t.Errorf("templ asked about ssr (SSR=%v):\n%s", opts.SSR, out)
	}
	if !strings.Contains(out, "ssr: no") {
		t.Errorf("summary lacks ssr: no:\n%s", out)
	}

	opts = defaults(dir)
	opts.UI = "inertia"
	out, err = runAccessible(t, &opts, []string{"ssr", "pwa"}, "y", "n", "y")
	if err != nil {
		t.Fatalf("inertia: %v\n%s", err, out)
	}
	if !opts.SSR || opts.PWA {
		t.Errorf("got SSR=%v PWA=%v, want true false", opts.SSR, opts.PWA)
	}
	if !strings.Contains(strings.ToLower(out), "server-side") {
		t.Errorf("inertia not asked about ssr:\n%s", out)
	}
}

func TestHuhPrompterSummaryListsSSRAndPWA(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "shop")
	opts := defaults(dir)
	opts.UI = "inertia"
	out, err := runAccessible(t, &opts, []string{"ssr", "pwa"}, "y", "n", "y")
	if err != nil {
		t.Fatalf("prompt: %v\n%s", err, out)
	}
	for _, s := range []string{"ssr: yes", "pwa: no"} {
		if !strings.Contains(out, s) {
			t.Errorf("summary lacks %q:\n%s", s, out)
		}
	}
	opts = defaults(dir)
	out, err = runAccessible(t, &opts, []string{"pwa"}, "y", "y")
	if err != nil {
		t.Fatalf("prompt: %v\n%s", err, out)
	}
	if !strings.Contains(out, "pwa: yes") || !strings.Contains(out, "ssr: no") {
		t.Errorf("summary wrong:\n%s", out)
	}
}

// With --ssr already given, choosing templ in the select is rejected inline.
func TestHuhPrompterUISelectChecksSSR(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "shop")
	opts := defaults(dir)
	opts.SSR = true
	out, err := runAccessible(t, &opts, []string{"ui"}, "1", "2", "y")
	if err != nil {
		t.Fatalf("prompt: %v\n%s", err, out)
	}
	if !strings.Contains(out, "--ssr needs --ui inertia") {
		t.Errorf("no inline ssr error:\n%s", out)
	}
	if opts.UI != "inertia" {
		t.Errorf("ui = %q, want inertia", opts.UI)
	}
}
