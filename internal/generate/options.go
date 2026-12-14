// Package generate renders a goknox project into a target directory.
package generate

import (
	"fmt"
	"path/filepath"
	"strings"

	"golang.org/x/mod/module"
)

// Options configures a generation run.
type Options struct {
	Dir, Module, AppName, UI string

	// SSR adds server-side rendering (Inertia only); PWA adds the manifest,
	// offline page and service worker.
	SSR, PWA bool

	// devUI skips CheckUI so that a ui overlay the CLI does not offer yet (a
	// new ui while it is being built, or a test fixture) can be generated.
	// Only RunArchives (the dev entry point used by internal/materialize) and
	// tests set it; the CLI cannot. The UI must still be a single path
	// segment, and the caller is responsible for the overlay existing: a ui
	// with no entries in the archive adds nothing.
	devUI bool
}

// Validate fills defaults and rejects unsupported or malformed values.
func (o *Options) Validate() error {
	if o.Dir == "" {
		return fmt.Errorf("target directory required")
	}
	base, err := DirName(o.Dir)
	if err != nil {
		return err
	}
	if o.Module == "" {
		o.Module = base
	}
	if o.AppName == "" {
		o.AppName = base
	}
	if o.UI == "" {
		o.UI = "templ"
	}

	if o.devUI {
		if err := checkSegment("ui", o.UI); err != nil {
			return err
		}
	} else if err := CheckUI(o.UI); err != nil {
		return err
	}
	if err := CheckSSR(o.UI, o.SSR); err != nil {
		return err
	}
	if err := CheckModule(o.Module); err != nil {
		return err
	}
	return CheckAppName(o.AppName)
}

// DirName returns the name Validate uses as the default module path and app
// name for dir: its last element, resolved against the working directory
// when dir is "." or the root.
func DirName(dir string) (string, error) {
	base := filepath.Base(filepath.Clean(dir))
	if base == "." || base == string(filepath.Separator) {
		abs, err := filepath.Abs(dir)
		if err != nil {
			return "", fmt.Errorf("resolve target directory: %w", err)
		}
		base = filepath.Base(abs)
	}
	return base, nil
}

// CheckUI reports why v is not a usable ui choice, or nil.
func CheckUI(v string) error {
	switch v {
	case "templ", "inertia":
		return nil
	default:
		return fmt.Errorf("unknown ui %q", v)
	}
}

// CheckSSR reports why ssr cannot be combined with ui, or nil: server-side
// rendering exists for Inertia only.
func CheckSSR(ui string, ssr bool) error {
	if ssr && ui != "inertia" {
		return fmt.Errorf("--ssr needs --ui inertia (ui is %q)", ui)
	}
	return nil
}

// checkSegment rejects a value that is not a single, plain path segment, as
// it names an overlay directory.
func checkSegment(kind, v string) error {
	if v == "" || v == "." || v == ".." || strings.ContainsAny(v, `/\`) {
		return fmt.Errorf("invalid %s %q", kind, v)
	}
	return nil
}

// CheckModule reports why m is not a valid module path, or nil.
func CheckModule(m string) error {
	if err := module.CheckImportPath(m); err != nil {
		return fmt.Errorf("invalid module path %q: %w", m, err)
	}
	return nil
}
