// Package vite renders asset tags for Vite entries, in dev (hot file written
// by laravel-vite-plugin) or prod (build manifest).
package vite

import (
	"encoding/json"
	"html"
	"html/template"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"strings"
	"sync"
)

type manifestEntry struct {
	File string   `json:"file"`
	CSS  []string `json:"css"`
}

// Vite resolves entries to HTML tags.
type Vite struct {
	hotFile string
	build   fs.FS
	log     *slog.Logger

	mu       sync.Mutex
	manifest map[string]manifestEntry

	warnMissing sync.Once
}

// New returns a helper. build must be rooted so manifest.json is at its top level.
func New(hotFile string, build fs.FS, log *slog.Logger) *Vite {
	if log == nil {
		log = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	return &Vite{hotFile: hotFile, build: build, log: log}
}

func (v *Vite) hotURL() (string, bool) {
	if v.hotFile == "" {
		return "", false
	}
	b, err := os.ReadFile(v.hotFile)
	if err != nil {
		return "", false
	}
	u := strings.TrimRight(strings.TrimSpace(string(b)), "/")
	return u, u != ""
}

// loadManifest reads manifest.json once it parses successfully; until then it
// is retried on each call so a build finished after serve is picked up.
func (v *Vite) loadManifest() (map[string]manifestEntry, bool) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.manifest != nil {
		return v.manifest, true
	}
	if v.build == nil {
		return nil, false
	}
	b, err := fs.ReadFile(v.build, "manifest.json")
	if err != nil {
		return nil, false
	}
	m := map[string]manifestEntry{}
	if err := json.Unmarshal(b, &m); err != nil {
		v.log.Warn("vite: invalid manifest.json", "error", err)
		return nil, false
	}
	v.manifest = m
	return m, true
}

func link(href string) string {
	return `<link rel="stylesheet" href="` + html.EscapeString(href) + `">`
}

func script(src string) string {
	return `<script type="module" src="` + html.EscapeString(src) + `"></script>`
}

func isCSS(p string) bool { return strings.HasSuffix(p, ".css") }

// tagWriter writes each asset URL's tag once: a CSS file a JS entry imports
// may also be passed as an entry of its own.
type tagWriter struct {
	sb   strings.Builder
	seen map[string]bool
}

func (w *tagWriter) add(url string) {
	if w.seen[url] {
		return
	}
	if w.seen == nil {
		w.seen = map[string]bool{}
	}
	w.seen[url] = true
	if isCSS(url) {
		w.sb.WriteString(link(url))
	} else {
		w.sb.WriteString(script(url))
	}
}

// Tags returns the tags for entries, each URL once. It never panics; with
// neither a hot file nor a manifest it returns "" and logs one warning.
func (v *Vite) Tags(entries ...string) template.HTML {
	var w tagWriter
	if hot, ok := v.hotURL(); ok {
		w.add(hot + "/@vite/client")
		for _, e := range entries {
			w.add(hot + "/" + e)
		}
		return template.HTML(w.sb.String()) //nolint:gosec // attributes escaped
	}
	m, ok := v.loadManifest()
	if !ok {
		v.warnMissing.Do(func() { v.log.Warn("vite: no manifest and no hot file") })
		return ""
	}
	for _, e := range entries {
		ent, found := m[e]
		if !found {
			v.log.Warn("vite: entry not in manifest", "entry", e)
			continue
		}
		for _, c := range ent.CSS {
			w.add("/build/" + c)
		}
		if ent.File != "" {
			w.add("/build/" + ent.File)
		}
	}
	return template.HTML(w.sb.String()) //nolint:gosec // attributes escaped
}
