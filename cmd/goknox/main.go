// Command goknox scaffolds Go web app projects.
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"

	"golang.org/x/term"

	"github.com/FACorreiaa/go-knox/internal/generate"
)

const usage = `usage: goknox new <dir> [--module m] [--name n] [--ui templ|inertia] [--proxy caddy] [--deploy hetzner] [--ssr] [--pwa] [-y]
`

// stderr is where run reports errors and usage; tests swap it.
var stderr io.Writer = os.Stderr

// errAborted is returned by a prompter when the user declines or cancels.
var errAborted = errors.New("aborted")

// prompter asks for the options that were not given on the command line.
type prompter interface {
	// Prompt edits opts in place, asking only for the fields named in missing
	// (a subset of "dir", "module", "name", "ui", "proxy", "deploy", "ssr", "pwa", in that
	// order), then asks for confirmation. It returns errAborted when the user
	// declines or cancels.
	Prompt(opts *generate.Options, missing []string) error
}

func main() {
	os.Exit(run(os.Args[1:], huhPrompter{accessible: os.Getenv("ACCESSIBLE") != ""}, isTerminal(os.Stdin, os.Stdout, os.Stderr)))
}

// isTerminal reports whether every file is a terminal. Prompts need stdin and
// both outputs: huh's full-screen form draws on stderr, its accessible
// prompts on stdout, so `goknox new shop 2>err.log` must not wait on a form
// nobody sees.
func isTerminal(files ...*os.File) bool {
	for _, f := range files {
		if !term.IsTerminal(int(f.Fd())) {
			return false
		}
	}
	return true
}

// run executes the CLI. p is consulted only when tty is true, -y is not set
// and at least one option was not given.
func run(args []string, p prompter, tty bool) int {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" || args[0] == "help" {
		fmt.Fprint(stderr, usage)
		return 2
	}
	if args[0] != "new" {
		fmt.Fprintf(stderr, "goknox: unknown command %q\n%s", args[0], usage)
		return 2
	}

	fs := flag.NewFlagSet("new", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() { fmt.Fprint(stderr, usage); fs.PrintDefaults() }
	var opts generate.Options
	var yes bool
	fs.StringVar(&opts.Module, "module", "", "Go module path (default: directory name)")
	fs.StringVar(&opts.AppName, "name", "", "application name (default: directory name)")
	fs.StringVar(&opts.UI, "ui", "templ", "UI stack: templ (templ, htmx, Alpine) or inertia (Inertia, React)")
	fs.StringVar(&opts.Proxy, "proxy", "caddy", "reverse proxy")
	fs.StringVar(&opts.Deploy, "deploy", "hetzner", "deploy target")
	fs.BoolVar(&opts.SSR, "ssr", false, "server-side rendering, Inertia only")
	fs.BoolVar(&opts.PWA, "pwa", false, "installable app: manifest, offline page, service worker")
	fs.BoolVar(&yes, "yes", false, "do not prompt; use defaults for options not given")
	fs.BoolVar(&yes, "y", false, "shorthand for --yes")

	// Allow the directory before or after flags (stdlib flag stops at first non-flag).
	var dirs []string
	rest := args[1:]
	for {
		if err := fs.Parse(rest); err != nil {
			return 2
		}
		if fs.NArg() == 0 {
			break
		}
		dirs = append(dirs, fs.Arg(0))
		rest = fs.Args()[1:]
	}
	if len(dirs) > 1 {
		fmt.Fprintf(stderr, "goknox: unexpected arguments: %v\n", dirs[1:])
		return 2
	}
	if len(dirs) == 1 {
		opts.Dir = dirs[0]
	}

	// Both flags given: fail now, before any prompt.
	given := map[string]bool{}
	fs.Visit(func(f *flag.Flag) { given[f.Name] = true })
	if given["ui"] && given["ssr"] {
		if err := generate.CheckSSR(opts.UI, opts.SSR); err != nil {
			fmt.Fprintf(stderr, "goknox: %v\n", err)
			return 1
		}
	}

	if tty && !yes {
		if missing := missingOptions(fs, opts.Dir != ""); len(missing) > 0 {
			if err := p.Prompt(&opts, missing); err != nil {
				if errors.Is(err, errAborted) {
					fmt.Fprintln(stderr, "goknox: aborted")
				} else {
					fmt.Fprintf(stderr, "goknox: %v\n", err)
				}
				return 1
			}
		}
	}

	if err := opts.Validate(); err != nil {
		fmt.Fprintf(stderr, "goknox: %v\n", err)
		return 1
	}
	if err := generate.Run(opts); err != nil {
		fmt.Fprintf(stderr, "goknox: %v\n", err)
		return 1
	}
	return 0
}

// missingOptions lists, in prompt order, the options not given on the command
// line. A flag is given when it was set; the dir when it was a positional
// argument.
func missingOptions(fs *flag.FlagSet, dirGiven bool) []string {
	given := map[string]bool{"dir": dirGiven}
	fs.Visit(func(f *flag.Flag) { given[f.Name] = true })
	var missing []string
	for _, name := range []string{"dir", "module", "name", "ui", "proxy", "deploy", "ssr", "pwa"} {
		if !given[name] {
			missing = append(missing, name)
		}
	}
	return missing
}
