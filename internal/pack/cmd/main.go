// Command pack archives a directory into a reproducible tar.gz.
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
	flag.Parse()
	if *src == "" || *out == "" {
		fmt.Fprintln(os.Stderr, "usage: pack -src DIR -out FILE")
		os.Exit(2)
	}
	var buf bytes.Buffer
	if err := pack.Pack(*src, &buf, pack.DefaultExclude); err != nil {
		fmt.Fprintln(os.Stderr, "pack:", err)
		os.Exit(1)
	}
	if err := os.WriteFile(*out, buf.Bytes(), 0o644); err != nil {
		fmt.Fprintln(os.Stderr, "pack:", err)
		os.Exit(1)
	}
}
