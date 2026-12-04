// Package public embeds the files served by the HTTP server: the Vite build
// output (served only under /build/) and the favicon.
package public

import (
	"embed"
	"io/fs"
)

// all: keeps build/.gitkeep, so the package compiles before the first
// `npm run build`.
//
//go:embed all:build favicon.ico
var embedded embed.FS

// Build is the Vite build output, rooted so manifest.json is at the top level.
// It backs both the asset tags (internal/vite) and the /build/ static route.
var Build fs.FS = mustSub(embedded, "build")

// Favicon is served at /favicon.ico.
var Favicon fs.FS = embedded

func mustSub(f fs.FS, dir string) fs.FS {
	sub, err := fs.Sub(f, dir)
	if err != nil {
		panic(err)
	}
	return sub
}
