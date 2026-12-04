// Command goknox scaffolds Go web app projects.
package main

import (
	"flag"
	"fmt"
	"os"

	"github.com/FACorreiaa/go-knox/internal/generate"
)

const usage = `usage: goknox new <dir> [--module m] [--name n] [--ui templ] [--proxy caddy] [--deploy hetzner]
`

func main() {
	os.Exit(run(os.Args[1:]))
}

func run(args []string) int {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" || args[0] == "help" {
		fmt.Fprint(os.Stderr, usage)
		return 2
	}
	if args[0] != "new" {
		fmt.Fprintf(os.Stderr, "goknox: unknown command %q\n%s", args[0], usage)
		return 2
	}

	fs := flag.NewFlagSet("new", flag.ContinueOnError)
	fs.Usage = func() { fmt.Fprint(os.Stderr, usage); fs.PrintDefaults() }
	var opts generate.Options
	fs.StringVar(&opts.Module, "module", "", "Go module path (default: directory name)")
	fs.StringVar(&opts.AppName, "name", "", "application name (default: directory name)")
	fs.StringVar(&opts.UI, "ui", "templ", "UI stack")
	fs.StringVar(&opts.Proxy, "proxy", "caddy", "reverse proxy")
	fs.StringVar(&opts.Deploy, "deploy", "hetzner", "deploy target")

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
		fmt.Fprintf(os.Stderr, "goknox: unexpected arguments: %v\n", dirs[1:])
		return 2
	}
	if len(dirs) == 1 {
		opts.Dir = dirs[0]
	}

	if err := opts.Validate(); err != nil {
		fmt.Fprintf(os.Stderr, "goknox: %v\n", err)
		return 1
	}
	if err := generate.Run(opts); err != nil {
		fmt.Fprintf(os.Stderr, "goknox: %v\n", err)
		return 1
	}
	return 0
}
