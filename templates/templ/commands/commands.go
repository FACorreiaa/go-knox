// Package commands holds the CLI commands and the dispatcher that runs them.
package commands

import (
	"context"
	"fmt"
	"io"
	"sort"
	"text/tabwriter"
)

// Command is one CLI subcommand.
type Command interface {
	Name() string
	Description() string
	Run(ctx context.Context, args []string) error
}

// Dispatch runs the command named by args[0]. With no args it runs "serve".
// "list" prints every command with its description, sorted by name.
func Dispatch(ctx context.Context, all []Command, args []string, out io.Writer) error {
	name := "serve"
	if len(args) > 0 {
		name = args[0]
		args = args[1:]
	}

	if name == "list" {
		return list(all, out)
	}
	for _, c := range all {
		if c.Name() == name {
			return c.Run(ctx, args)
		}
	}
	return fmt.Errorf("unknown command %q", name)
}

func list(all []Command, out io.Writer) error {
	sorted := append([]Command(nil), all...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].Name() < sorted[j].Name() })

	tw := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	for _, c := range sorted {
		fmt.Fprintf(tw, "%s\t%s\n", c.Name(), c.Description())
	}
	return tw.Flush()
}
