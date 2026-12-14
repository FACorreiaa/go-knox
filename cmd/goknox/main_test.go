package main

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/FACorreiaa/go-knox/internal/generate"
)

type fakePrompter struct {
	set     func(*generate.Options)
	err     error
	called  bool
	missing []string
}

func (f *fakePrompter) Prompt(opts *generate.Options, missing []string) error {
	f.called = true
	f.missing = missing
	if f.set != nil {
		f.set(opts)
	}
	return f.err
}

// captureStderr swaps the package stderr for a buffer for the test's duration.
func captureStderr(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	old := stderr
	stderr = &buf
	t.Cleanup(func() { stderr = old })
	return &buf
}

func TestRunNoTTYUnchanged(t *testing.T) {
	errBuf := captureStderr(t)
	fake := &fakePrompter{}
	if code := run([]string{"new"}, fake, false); code != 1 {
		t.Fatalf("no dir: exit %d, want 1", code)
	}
	if !strings.Contains(errBuf.String(), "target directory required") {
		t.Fatalf("stderr %q lacks %q", errBuf, "target directory required")
	}
	if fake.called {
		t.Fatal("prompter called without a tty")
	}

	dir := filepath.Join(t.TempDir(), "shop")
	if code := run([]string{"new", dir}, fake, false); code != 0 {
		t.Fatalf("exit %d, want 0; stderr: %s", code, errBuf)
	}
	if _, err := os.Stat(filepath.Join(dir, "go.mod")); err != nil {
		t.Fatal(err)
	}
	if fake.called {
		t.Fatal("prompter called without a tty")
	}
}

func TestRunYesSkipsPrompts(t *testing.T) {
	errBuf := captureStderr(t)
	for _, flag := range []string{"-y", "--yes"} {
		t.Run(flag, func(t *testing.T) {
			fake := &fakePrompter{}
			dir := filepath.Join(t.TempDir(), "shop")
			if code := run([]string{"new", dir, flag}, fake, true); code != 0 {
				t.Fatalf("exit %d, want 0; stderr: %s", code, errBuf)
			}
			if fake.called {
				t.Fatal("prompter called despite " + flag)
			}
			if _, err := os.Stat(filepath.Join(dir, "go.mod")); err != nil {
				t.Fatal(err)
			}
		})
	}
}

// --ui inertia through the flag generates the Inertia app: its React entry
// and root template, the shared SSE client, and none of the Templ views.
func TestRunUIInertia(t *testing.T) {
	errBuf := captureStderr(t)
	dir := filepath.Join(t.TempDir(), "shop")
	if code := run([]string{"new", dir, "--ui", "inertia", "-y"}, &fakePrompter{}, true); code != 0 {
		t.Fatalf("exit %d, want 0; stderr: %s", code, errBuf)
	}
	for _, p := range []string{"resources/js/app.tsx", "views/app.html", "internal/web/inertia.go", "resources/js/sse.ts"} {
		if _, err := os.Stat(filepath.Join(dir, p)); err != nil {
			t.Errorf("missing %s: %v", p, err)
		}
	}
	for _, p := range []string{"resources/js/app.ts", "internal/web/render.go", "views/pages", "resources/js/alpine"} {
		if _, err := os.Stat(filepath.Join(dir, p)); err == nil {
			t.Errorf("%s exists in the Inertia app", p)
		}
	}
}

func TestRunPromptsOnlyMissing(t *testing.T) {
	errBuf := captureStderr(t)
	fake := &fakePrompter{set: func(o *generate.Options) { o.Module = "example.com/shop" }}
	dir := filepath.Join(t.TempDir(), "shop")
	if code := run([]string{"new", dir, "--ui", "templ"}, fake, true); code != 0 {
		t.Fatalf("exit %d, want 0; stderr: %s", code, errBuf)
	}
	if want := []string{"module", "name", "ssr", "pwa"}; !reflect.DeepEqual(fake.missing, want) {
		t.Fatalf("missing = %q, want %q", fake.missing, want)
	}
	b, err := os.ReadFile(filepath.Join(dir, "go.mod"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(string(b), "module example.com/shop") {
		t.Fatalf("go.mod starts %q", strings.SplitN(string(b), "\n", 2)[0])
	}
}

func TestRunMissingDirListedFirst(t *testing.T) {
	errBuf := captureStderr(t)
	dir := filepath.Join(t.TempDir(), "shop")
	fake := &fakePrompter{set: func(o *generate.Options) { o.Dir = dir }}
	if code := run([]string{"new", "--module", "example.com/shop"}, fake, true); code != 0 {
		t.Fatalf("exit %d, want 0; stderr: %s", code, errBuf)
	}
	if want := []string{"dir", "name", "ui", "ssr", "pwa"}; !reflect.DeepEqual(fake.missing, want) {
		t.Fatalf("missing = %q, want %q", fake.missing, want)
	}
	if _, err := os.Stat(filepath.Join(dir, "go.mod")); err != nil {
		t.Fatal(err)
	}
}

func TestRunNothingMissingNoPrompt(t *testing.T) {
	errBuf := captureStderr(t)
	fake := &fakePrompter{}
	dir := filepath.Join(t.TempDir(), "shop")
	args := []string{"new", dir, "--module", "example.com/shop", "--name", "Shop", "--ui", "templ", "--ssr=false", "--pwa=false"}
	if code := run(args, fake, true); code != 0 {
		t.Fatalf("exit %d, want 0; stderr: %s", code, errBuf)
	}
	if fake.called {
		t.Fatal("prompter called with nothing missing")
	}
}

func TestRunPromptAborted(t *testing.T) {
	errBuf := captureStderr(t)
	fake := &fakePrompter{err: errAborted}
	dir := filepath.Join(t.TempDir(), "shop")
	if code := run([]string{"new", dir}, fake, true); code != 1 {
		t.Fatalf("exit %d, want 1", code)
	}
	if got := errBuf.String(); got != "goknox: aborted\n" {
		t.Fatalf("stderr %q, want %q", got, "goknox: aborted\n")
	}
	entries, err := os.ReadDir(dir)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if len(entries) > 0 {
		t.Fatalf("%s has %d entries after abort", dir, len(entries))
	}
}

func TestRunPromptError(t *testing.T) {
	errBuf := captureStderr(t)
	fake := &fakePrompter{err: os.ErrClosed}
	dir := filepath.Join(t.TempDir(), "shop")
	if code := run([]string{"new", dir}, fake, true); code != 1 {
		t.Fatalf("exit %d, want 1", code)
	}
	if want := "goknox: " + os.ErrClosed.Error() + "\n"; errBuf.String() != want {
		t.Fatalf("stderr %q, want %q", errBuf, want)
	}
}

func TestRunPromptedValueValidated(t *testing.T) {
	errBuf := captureStderr(t)
	fake := &fakePrompter{set: func(o *generate.Options) { o.UI = "vue" }}
	dir := filepath.Join(t.TempDir(), "shop")
	if code := run([]string{"new", dir}, fake, true); code != 1 {
		t.Fatalf("exit %d, want 1", code)
	}
	if !strings.Contains(errBuf.String(), `unknown ui "vue"`) {
		t.Fatalf("stderr %q lacks the unknown-ui message", errBuf)
	}
}

// --proxy and --deploy were removed in phase 4: an old script that still
// passes them fails with usage and writes nothing.
func TestRunRejectsRemovedFlags(t *testing.T) {
	for _, f := range []string{"proxy", "deploy"} {
		t.Run(f, func(t *testing.T) {
			errBuf := captureStderr(t)
			dir := filepath.Join(t.TempDir(), "shop")
			if code := run([]string{"new", dir, "-y", "--" + f, "x"}, &fakePrompter{}, true); code != 2 {
				t.Fatalf("exit %d, want 2", code)
			}
			if !strings.Contains(errBuf.String(), "flag provided but not defined: -"+f) {
				t.Fatalf("stderr %q lacks the unknown-flag error", errBuf)
			}
			if _, err := os.Stat(dir); !os.IsNotExist(err) {
				t.Fatalf("%s exists after a rejected flag (err %v)", dir, err)
			}
		})
	}
}

func TestUsageMentionsYes(t *testing.T) {
	errBuf := captureStderr(t)
	if code := run([]string{"--help"}, &fakePrompter{}, true); code != 2 {
		t.Fatalf("exit %d, want 2", code)
	}
	if !strings.Contains(errBuf.String(), "[--pwa] [-y]") {
		t.Fatalf("usage %q lacks [-y]", errBuf)
	}
}

func TestRunSSRWithTemplFails(t *testing.T) {
	errBuf := captureStderr(t)
	dir := filepath.Join(t.TempDir(), "shop")
	if code := run([]string{"new", dir, "--ui", "templ", "--ssr", "-y"}, &fakePrompter{}, false); code != 1 {
		t.Fatalf("exit %d, want 1", code)
	}
	if !strings.Contains(errBuf.String(), "--ssr needs --ui inertia") {
		t.Fatalf("stderr %q lacks the ssr message", errBuf)
	}
	if _, err := os.Stat(dir); err == nil {
		t.Fatal("dir was created")
	}
}

func TestRunSSRWithTemplFailsBeforePrompt(t *testing.T) {
	errBuf := captureStderr(t)
	fake := &fakePrompter{}
	dir := filepath.Join(t.TempDir(), "shop")
	if code := run([]string{"new", dir, "--ui", "templ", "--ssr"}, fake, true); code != 1 {
		t.Fatalf("exit %d, want 1", code)
	}
	if fake.called {
		t.Fatal("prompter called before the --ssr check")
	}
	if !strings.Contains(errBuf.String(), "--ssr needs --ui inertia") {
		t.Fatalf("stderr %q lacks the ssr message", errBuf)
	}
}

func TestRunSSRPWAGivenNotPrompted(t *testing.T) {
	errBuf := captureStderr(t)
	fake := &fakePrompter{}
	dir := filepath.Join(t.TempDir(), "shop")
	args := []string{"new", dir, "--module", "m", "--name", "n", "--ui", "inertia", "--ssr", "--pwa"}
	if code := run(args, fake, true); code != 0 {
		t.Fatalf("exit %d; stderr: %s", code, errBuf)
	}
	if fake.called {
		t.Fatalf("prompter called, missing %q", fake.missing)
	}
}

func TestUsageMentionsSSRAndPWA(t *testing.T) {
	if !strings.Contains(usage, "[--ssr]") || !strings.Contains(usage, "[--pwa]") {
		t.Fatalf("usage %q lacks --ssr/--pwa", usage)
	}
}
