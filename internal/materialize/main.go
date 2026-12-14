// Command materialize generates a project from the working tree's reference
// app and overlays, for developing and testing an overlay (make inertia-ref).
//
//	go run ./internal/materialize -ui inertia -out build/inertia
//
// It packs templates/templ and overlays under -root as they are on disk, with
// pack.DefaultExclude but no git filter, so uncommitted overlay edits are
// included while node_modules, tmp, *_templ.go, public/build output and .env
// files are left out as in the embedded archives. It then generates with
// module "app" and app name "app" (the reference app's own names), the given
// ui and the default proxy and deploy, replacing -out if it exists.
//
// It generates through generate.RunArchives, which bypasses CheckUI: a ui the
// CLI does not offer yet (a new overlay while it is being built) can still be
// materialised.
// Because of that bypass this tool checks itself that overlays/ui/<ui> exists
// (any ui other than templ, which is the base) and fails if it does not. The
// same goes for overlays/ssr with -ssr and overlays/pwa/shared plus
// overlays/pwa/<ui> with -pwa. -ssr still needs -ui inertia (generate.CheckSSR).
package main

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/FACorreiaa/go-knox/internal/generate"
	"github.com/FACorreiaa/go-knox/internal/pack"
)

func main() {
	root := flag.String("root", ".", "goknox repository root (holds templates/templ and overlays)")
	ui := flag.String("ui", "inertia", "ui overlay to apply (templ applies none)")
	out := flag.String("out", "", "output directory; replaced if it exists")
	ssr := flag.Bool("ssr", false, "apply overlays/ssr (needs -ui inertia)")
	pwa := flag.Bool("pwa", false, "apply overlays/pwa/shared and overlays/pwa/<ui>")
	flag.Parse()
	if err := materializeFlags(*root, *ui, *out, *ssr, *pwa); err != nil {
		fmt.Fprintln(os.Stderr, "materialize:", err)
		os.Exit(1)
	}
	fmt.Printf("materialize: ui %s (ssr %v, pwa %v) from the working tree into %s\n", *ui, *ssr, *pwa, *out)
}

func materialize(root, ui, out string) error {
	return materializeFlags(root, ui, out, false, false)
}

func materializeFlags(root, ui, out string, ssr, pwa bool) error {
	if ui == "" || ui == "." || ui == ".." || strings.ContainsAny(ui, `/\`) {
		return fmt.Errorf("invalid ui %q", ui)
	}
	if err := generate.CheckSSR(ui, ssr); err != nil {
		return err
	}
	if out == "" {
		return errors.New("-out is required")
	}
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return err
	}
	absOut, err := filepath.Abs(out)
	if err != nil {
		return err
	}
	cwd, err := os.Getwd()
	if err != nil {
		return err
	}
	ref := filepath.Join(absRoot, "templates", "templ")
	ovl := filepath.Join(absRoot, "overlays")
	build := filepath.Join(absRoot, "build")

	// -out is replaced wholesale, so (belt) inside the repository it must be
	// below build/, and nowhere may it hold the working directory or the
	// repository; and (braces) an existing, non-empty -out must carry the
	// marker this tool writes, so only a previous output is ever replaced.
	switch {
	case within(absOut, cwd):
		return fmt.Errorf("-out %s is the working directory or one of its parents", out)
	case within(absOut, absRoot):
		return fmt.Errorf("-out %s is the repository root or one of its parents", out)
	case within(absRoot, absOut) && (absOut == build || !within(build, absOut)):
		return fmt.Errorf("-out %s is inside the repository but not below %s", out, build)
	}
	if err := replaceable(absOut); err != nil {
		return fmt.Errorf("-out %s: %w", out, err)
	}

	if ui != "templ" {
		dir := filepath.Join(ovl, "ui", ui)
		if st, err := os.Stat(dir); err != nil || !st.IsDir() {
			return fmt.Errorf("overlay %s not found; materialise needs overlays/ui/%s", dir, ui)
		}
	}

	var need []string
	if ssr {
		need = append(need, "ssr")
	}
	if pwa {
		need = append(need, "pwa/shared", "pwa/"+ui)
	}
	for _, n := range need {
		dir := filepath.Join(ovl, filepath.FromSlash(n))
		if st, err := os.Stat(dir); err != nil || !st.IsDir() {
			return fmt.Errorf("overlay %s not found; materialise needs overlays/%s", dir, n)
		}
	}

	var templ, overlays bytes.Buffer
	if err := pack.Pack(ref, &templ, pack.DefaultExclude); err != nil {
		return fmt.Errorf("pack %s: %w", ref, err)
	}
	if err := pack.Pack(ovl, &overlays, pack.DefaultExclude); err != nil {
		return fmt.Errorf("pack %s: %w", ovl, err)
	}

	// Generate into a sibling temp dir and swap it in, so a failed run keeps
	// the last good output.
	parent := filepath.Dir(absOut)
	if err := os.MkdirAll(parent, 0o755); err != nil {
		return err
	}
	tmp, err := os.MkdirTemp(parent, ".materialize-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	gen := filepath.Join(tmp, "app")
	opts := generate.Options{Dir: gen, Module: "app", AppName: "app", UI: ui, SSR: ssr, PWA: pwa}
	if err := generate.RunArchives(opts, templ.Bytes(), overlays.Bytes(), io.Discard); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(gen, marker), []byte(markerText), 0o644); err != nil {
		return err
	}
	if err := os.RemoveAll(absOut); err != nil {
		return fmt.Errorf("replace %s: %w", out, err)
	}
	if err := os.Rename(gen, absOut); err != nil {
		return fmt.Errorf("replace %s: %w", out, err)
	}
	return nil
}

// marker is written into every output; an existing non-empty directory
// without it is never replaced.
const (
	marker     = ".goknox-materialized"
	markerText = "Generated by go run ./internal/materialize; replaced on every run.\n"
)

// replaceable reports why the existing path p may not be replaced: it is not
// a directory, or it is a non-empty directory without the marker. A missing
// path or an empty directory is fine.
func replaceable(p string) error {
	st, err := os.Lstat(p)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !st.IsDir() {
		return errors.New("exists and is not a directory")
	}
	ents, err := os.ReadDir(p)
	if err != nil {
		return err
	}
	if len(ents) == 0 {
		return nil
	}
	if _, err := os.Lstat(filepath.Join(p, marker)); err != nil {
		return fmt.Errorf("is not empty and has no %s, so it is not a previous output; remove it yourself", marker)
	}
	return nil
}

// within reports whether p is dir or lies below it.
func within(dir, p string) bool {
	rel, err := filepath.Rel(dir, p)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}
