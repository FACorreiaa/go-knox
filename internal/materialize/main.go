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
// CLI does not offer yet (inertia, until it ships) can still be materialised.
// Because of that bypass this tool checks itself that overlays/ui/<ui> exists
// (any ui other than templ, which is the base) and fails if it does not.
package main

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"io"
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
	flag.Parse()
	if err := materialize(*root, *ui, *out); err != nil {
		fmt.Fprintln(os.Stderr, "materialize:", err)
		os.Exit(1)
	}
	fmt.Printf("materialize: ui %s from the working tree into %s\n", *ui, *out)
}

func materialize(root, ui, out string) error {
	if ui == "" || ui == "." || ui == ".." || strings.ContainsAny(ui, `/\`) {
		return fmt.Errorf("invalid ui %q", ui)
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

	// -out is removed wholesale, so it must not hold the working directory,
	// the repository, or any of the sources being packed.
	switch {
	case within(absOut, cwd):
		return fmt.Errorf("-out %s is the working directory or one of its parents", out)
	case within(absOut, absRoot):
		return fmt.Errorf("-out %s is the repository root or one of its parents", out)
	case within(ref, absOut), within(ovl, absOut):
		return fmt.Errorf("-out %s is inside the sources it is generated from", out)
	}

	if ui != "templ" {
		dir := filepath.Join(ovl, "ui", ui)
		if st, err := os.Stat(dir); err != nil || !st.IsDir() {
			return fmt.Errorf("overlay %s not found; materialise needs overlays/ui/%s", dir, ui)
		}
	}

	var templ, overlays bytes.Buffer
	if err := pack.Pack(ref, &templ, pack.DefaultExclude); err != nil {
		return fmt.Errorf("pack %s: %w", ref, err)
	}
	if err := pack.Pack(ovl, &overlays, pack.DefaultExclude); err != nil {
		return fmt.Errorf("pack %s: %w", ovl, err)
	}

	if err := os.RemoveAll(absOut); err != nil {
		return fmt.Errorf("replace %s: %w", out, err)
	}
	opts := generate.Options{Dir: absOut, Module: "app", AppName: "app", UI: ui}
	return generate.RunArchives(opts, templ.Bytes(), overlays.Bytes(), io.Discard)
}

// within reports whether p is dir or lies below it.
func within(dir, p string) bool {
	rel, err := filepath.Rel(dir, p)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}
