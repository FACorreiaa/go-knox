// Command pack archives a directory into a reproducible tar.gz.
//
// With -git only files git tracks under -src are packed (DefaultExclude still
// applies), and pack refuses to run while -src holds untracked files that git
// does not ignore, so nothing stray ships and nothing new is silently dropped.
//
// With -check it writes nothing: it packs -src in memory and compares the
// archive contents (entry names, types, modes, sha256 of each file) with the
// existing -out file, exiting 1 with a summary when -out is stale. Compressed
// bytes are not compared because they depend on the Go compress/flate version.
package main

import (
	"bytes"
	"flag"
	"fmt"
	"os"

	"github.com/FACorreiaa/go-knox/internal/pack"
)

func main() {
	src := flag.String("src", "", "source directory")
	out := flag.String("out", "", "output .tar.gz path")
	check := flag.Bool("check", false, "verify -out matches -src instead of writing it")
	gitOnly := flag.Bool("git", false, "pack only git-tracked files; refuse untracked, unignored ones")
	flag.Parse()
	if *src == "" || *out == "" {
		fmt.Fprintln(os.Stderr, "usage: pack [-check] [-git] -src DIR -out FILE")
		os.Exit(2)
	}
	exclude := pack.DefaultExclude
	if *gitOnly {
		tracked, untracked, err := pack.GitFiles(*src)
		if err != nil {
			fmt.Fprintln(os.Stderr, "pack:", err)
			os.Exit(1)
		}
		var stray []string
		for _, f := range untracked {
			if !pack.DefaultExclude(f, false) {
				stray = append(stray, f)
			}
		}
		if len(stray) > 0 {
			fmt.Fprintf(os.Stderr, "pack: %s has %d untracked files; git add or remove them:\n", *src, len(stray))
			for _, f := range stray {
				fmt.Fprintln(os.Stderr, "  "+f)
			}
			os.Exit(1)
		}
		exclude = pack.OnlyFiles(tracked, pack.DefaultExclude)
	}
	var buf bytes.Buffer
	if err := pack.Pack(*src, &buf, exclude); err != nil {
		fmt.Fprintln(os.Stderr, "pack:", err)
		os.Exit(1)
	}
	if *check {
		os.Exit(runCheck(*src, *out, buf.Bytes()))
	}
	if err := os.WriteFile(*out, buf.Bytes(), 0o644); err != nil {
		fmt.Fprintln(os.Stderr, "pack:", err)
		os.Exit(1)
	}
}

func runCheck(src, out string, fresh []byte) int {
	existing, err := os.ReadFile(out)
	if err != nil {
		fmt.Fprintf(os.Stderr, "pack: %s is stale: %v\n", out, err)
		return 1
	}
	diff, err := pack.Diff(existing, fresh)
	if err != nil {
		fmt.Fprintf(os.Stderr, "pack: %s is stale: %v\n", out, err)
		return 1
	}
	if len(diff) == 0 {
		fmt.Printf("pack: %s is up to date with %s\n", out, src)
		return 0
	}
	fmt.Fprintf(os.Stderr, "pack: %s is stale with %s (%d entries differ; run make pack):\n", out, src, len(diff))
	for _, l := range diff {
		fmt.Fprintln(os.Stderr, "  "+l)
	}
	return 1
}
