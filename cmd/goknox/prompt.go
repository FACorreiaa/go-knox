package main

import (
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"

	"charm.land/huh/v2"

	"github.com/FACorreiaa/go-knox/internal/generate"
)

// huhPrompter asks for missing options with huh forms. accessible selects
// huh's plain-text prompts (set from the ACCESSIBLE environment variable).
type huhPrompter struct{ accessible bool }

// Prompt implements prompter on the process's stdin, drawing on stderr (the
// full-screen form) or stdout (accessible prompts).
func (h huhPrompter) Prompt(opts *generate.Options, missing []string) error {
	return h.prompt(opts, missing, nil, nil)
}

// prompt runs the forms on in and out; nil means huh's defaults (stdin, and
// stdout or stderr depending on the mode).
func (h huhPrompter) prompt(opts *generate.Options, missing []string, in io.Reader, out io.Writer) error {
	runForm := func(groups ...*huh.Group) error {
		f := huh.NewForm(groups...).WithAccessible(h.accessible)
		if in != nil {
			f = f.WithInput(in)
		}
		if out != nil {
			f = f.WithOutput(out)
		}
		if err := f.Run(); err != nil {
			if errors.Is(err, huh.ErrUserAborted) {
				return errAborted
			}
			return err
		}
		return nil
	}
	asks := func(name string) bool { return slices.Contains(missing, name) }

	// The dir comes first, on its own, because module and name default to it.
	if asks("dir") {
		err := runForm(huh.NewGroup(huh.NewInput().
			Title("Target directory").
			Value(&opts.Dir).
			Validate(func(s string) error {
				if strings.TrimSpace(s) == "" {
					return errors.New("target directory required")
				}
				return nil
			})))
		if err != nil {
			return err
		}
		// Accessible mode returns an empty answer on EOF instead of an error.
		opts.Dir = strings.TrimSpace(opts.Dir)
		if opts.Dir == "" {
			return errAborted
		}
	}
	base, err := generate.DirName(opts.Dir)
	if err != nil {
		return err
	}
	if opts.Module == "" {
		opts.Module = base
	}
	if opts.AppName == "" {
		opts.AppName = base
	}

	// A blank text answer means "the directory name", as it does for Validate,
	// so it is checked as that name. (Accessible mode validates the raw line
	// before applying the pre-fill, so Enter there arrives here as "".)
	orBase := func(check func(string) error) func(string) error {
		return func(s string) error {
			if strings.TrimSpace(s) == "" {
				return check(base)
			}
			return check(s)
		}
	}
	// huh's accessible prompts print only the title, so show the pre-fill there.
	title := func(t, def string) string {
		if h.accessible {
			return fmt.Sprintf("%s [%s]", t, def)
		}
		return t
	}

	var fields []huh.Field
	if asks("module") {
		fields = append(fields, huh.NewInput().
			Title(title("Go module path", opts.Module)).
			Value(&opts.Module).
			Validate(orBase(generate.CheckModule)))
	}
	if asks("name") {
		fields = append(fields, huh.NewInput().
			Title(title("App name", opts.AppName)).
			Value(&opts.AppName).
			Validate(orBase(generate.CheckAppName)))
	}
	// huh has no disabled options: later-phase values are listed with their
	// phase and rejected inline by the same checks Validate uses.
	if asks("ui") {
		fields = append(fields, huh.NewSelect[string]().
			Title("UI").
			Options(
				huh.NewOption("templ", "templ"),
				huh.NewOption("inertia", "inertia"),
			).
			Value(&opts.UI).
			Validate(func(v string) error {
				if err := generate.CheckUI(v); err != nil {
					return err
				}
				return generate.CheckSSR(v, opts.SSR)
			}))
	}
	if asks("proxy") {
		fields = append(fields, huh.NewSelect[string]().
			Title("Reverse proxy").
			Options(
				huh.NewOption("caddy", "caddy"),
				huh.NewOption("nginx (phase 4)", "nginx"),
			).
			Value(&opts.Proxy).
			Validate(generate.CheckProxy))
	}
	if asks("deploy") {
		fields = append(fields, huh.NewSelect[string]().
			Title("Deploy target").
			Options(
				huh.NewOption("hetzner", "hetzner"),
				huh.NewOption("k8s (phase 4)", "k8s"),
				huh.NewOption("aws (phase 4)", "aws"),
				huh.NewOption("cloudflare (phase 4)", "cloudflare"),
			).
			Value(&opts.Deploy).
			Validate(generate.CheckDeploy))
	}
	if len(fields) > 0 {
		if err := runForm(huh.NewGroup(fields...)); err != nil {
			return err
		}
	}
	// SSR only exists for inertia, so its confirm follows the UI answer.
	var extras []huh.Field
	if asks("ssr") && opts.UI == "inertia" {
		extras = append(extras, huh.NewConfirm().
			Title("Server-side rendering (SSR)?").
			Value(&opts.SSR))
	}
	if asks("pwa") {
		extras = append(extras, huh.NewConfirm().
			Title("Installable app (PWA: manifest, offline page, service worker)?").
			Value(&opts.PWA))
	}
	if len(extras) > 0 {
		if err := runForm(huh.NewGroup(extras...)); err != nil {
			return err
		}
	}
	opts.Module = strings.TrimSpace(opts.Module)
	if opts.Module == "" {
		opts.Module = base
	}
	if strings.TrimSpace(opts.AppName) == "" {
		opts.AppName = base
	}

	yesNo := func(b bool) string {
		if b {
			return "yes"
		}
		return "no"
	}
	summary := fmt.Sprintf("module: %s\nname: %s\nui: %s\nproxy: %s\ndeploy: %s\nssr: %s\npwa: %s",
		opts.Module, opts.AppName, opts.UI, opts.Proxy, opts.Deploy, yesNo(opts.SSR), yesNo(opts.PWA))
	ok := true
	confirm := huh.NewConfirm().
		Title(fmt.Sprintf("Create %s?", opts.Dir)).
		Description(summary).
		Value(&ok)
	group := huh.NewGroup(confirm)
	if h.accessible {
		// huh's accessible confirm prints only its title.
		group = huh.NewGroup(huh.NewNote().Description(summary), confirm)
	}
	if err := runForm(group); err != nil {
		return err
	}
	if !ok {
		return errAborted
	}
	return nil
}
