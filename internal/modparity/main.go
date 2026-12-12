// Command modparity checks that a go.mod keeps every module a base go.mod
// requires, direct or indirect, at the same version. Extra modules are
// allowed. `go mod tidy -diff` does not catch version drift, so make
// inertia-test runs this on the materialised Inertia app against the
// reference app's go.mod.
//
//	go run ./internal/modparity BASE_GO_MOD OTHER_GO_MOD
//
// It exits 1 listing each differing module as "path base-version != other-version"
// (or "!= missing").
package main

import (
	"fmt"
	"os"

	"golang.org/x/mod/modfile"
)

func main() {
	if len(os.Args) != 3 {
		fmt.Fprintln(os.Stderr, "usage: modparity BASE_GO_MOD OTHER_GO_MOD")
		os.Exit(2)
	}
	base, err := os.ReadFile(os.Args[1])
	if err != nil {
		fmt.Fprintln(os.Stderr, "modparity:", err)
		os.Exit(1)
	}
	other, err := os.ReadFile(os.Args[2])
	if err != nil {
		fmt.Fprintln(os.Stderr, "modparity:", err)
		os.Exit(1)
	}
	d, err := diff(base, other)
	if err != nil {
		fmt.Fprintln(os.Stderr, "modparity:", err)
		os.Exit(1)
	}
	if len(d) > 0 {
		fmt.Fprintf(os.Stderr, "modparity: %s does not require %d module(s) of %s at the same version:\n", os.Args[2], len(d), os.Args[1])
		for _, l := range d {
			fmt.Fprintln(os.Stderr, "  "+l)
		}
		os.Exit(1)
	}
	fmt.Printf("modparity: %s requires every module of %s at the same version\n", os.Args[2], os.Args[1])
}

// diff returns one line per module required by base that other requires at a
// different version or not at all, in base's order.
func diff(base, other []byte) ([]string, error) {
	bf, err := modfile.ParseLax("base go.mod", base, nil)
	if err != nil {
		return nil, err
	}
	of, err := modfile.ParseLax("other go.mod", other, nil)
	if err != nil {
		return nil, err
	}
	have := map[string]string{}
	for _, r := range of.Require {
		have[r.Mod.Path] = r.Mod.Version
	}
	var out []string
	for _, r := range bf.Require {
		v, ok := have[r.Mod.Path]
		switch {
		case !ok:
			out = append(out, fmt.Sprintf("%s %s != missing", r.Mod.Path, r.Mod.Version))
		case v != r.Mod.Version:
			out = append(out, fmt.Sprintf("%s %s != %s", r.Mod.Path, r.Mod.Version, v))
		}
	}
	return out, nil
}
