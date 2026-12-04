// Package generate renders a goknox project into a target directory.
package generate

import (
	"fmt"
	"path/filepath"

	"golang.org/x/mod/module"
)

// Options configures a generation run.
type Options struct {
	Dir, Module, AppName, UI, Proxy, Deploy string
}

// Validate fills defaults and rejects unsupported or malformed values.
func (o *Options) Validate() error {
	if o.Dir == "" {
		return fmt.Errorf("target directory required")
	}
	base := filepath.Base(filepath.Clean(o.Dir))
	if base == "." || base == string(filepath.Separator) {
		abs, err := filepath.Abs(o.Dir)
		if err != nil {
			return fmt.Errorf("resolve target directory: %w", err)
		}
		base = filepath.Base(abs)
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
	if o.Proxy == "" {
		o.Proxy = "caddy"
	}
	if o.Deploy == "" {
		o.Deploy = "hetzner"
	}

	switch o.UI {
	case "templ":
	case "inertia":
		return fmt.Errorf("ui %q arrives in phase 3", o.UI)
	default:
		return fmt.Errorf("unknown ui %q", o.UI)
	}
	switch o.Proxy {
	case "caddy":
	case "nginx":
		return fmt.Errorf("proxy %q arrives in phase 4", o.Proxy)
	default:
		return fmt.Errorf("unknown proxy %q", o.Proxy)
	}
	switch o.Deploy {
	case "hetzner":
	case "k8s", "aws", "cloudflare":
		return fmt.Errorf("deploy %q arrives in phase 4", o.Deploy)
	default:
		return fmt.Errorf("unknown deploy %q", o.Deploy)
	}

	if err := module.CheckImportPath(o.Module); err != nil {
		return fmt.Errorf("invalid module path %q: %w", o.Module, err)
	}
	if err := checkAppName(o.AppName); err != nil {
		return fmt.Errorf("invalid app name %q: %w", o.AppName, err)
	}
	return nil
}
