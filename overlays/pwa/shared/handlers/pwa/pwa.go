// Package pwa serves the web app manifest and the service worker.
//
// The service worker precaches only what the build produced (the Vite
// manifest), the offline page and the icons. See sw.js for the rules.
package pwa

import (
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"path"
	"slices"
	"strings"
	"text/template"

	"github.com/labstack/echo/v5"
)

// OfflineURL is the page the service worker shows when a navigation fails.
const OfflineURL = "/pwa/offline.html"

// cachePrefix starts every cache name. The worker deletes the caches that
// start with it and are not its own.
const cachePrefix = "goknox-pwa-"

// pwaFiles are the files of the PWA asset FS that are precached, by name.
var pwaFiles = []string{
	"offline.html",
	"icon-192.png",
	"icon-512.png",
	"icon-maskable-512.png",
	"apple-touch-icon.png",
}

//go:embed sw.js
var swSource string

var swTemplate = template.Must(template.New("sw.js").Parse(swSource))

type icon struct {
	Src     string `json:"src"`
	Sizes   string `json:"sizes"`
	Type    string `json:"type"`
	Purpose string `json:"purpose,omitempty"`
}

type manifest struct {
	Name            string `json:"name"`
	ShortName       string `json:"short_name"`
	StartURL        string `json:"start_url"`
	Scope           string `json:"scope"`
	Display         string `json:"display"`
	BackgroundColor string `json:"background_color"`
	ThemeColor      string `json:"theme_color"`
	Icons           []icon `json:"icons"`
}

// Manifest serves the web app manifest for appName.
func Manifest(appName string) echo.HandlerFunc {
	body, err := json.Marshal(manifest{
		Name:            appName,
		ShortName:       appName,
		StartURL:        "/",
		Scope:           "/",
		Display:         "standalone",
		BackgroundColor: "#ffffff",
		ThemeColor:      "#4f46e5",
		Icons: []icon{
			{Src: "/pwa/icon-192.png", Sizes: "192x192", Type: "image/png"},
			{Src: "/pwa/icon-512.png", Sizes: "512x512", Type: "image/png"},
			{Src: "/pwa/icon-maskable-512.png", Sizes: "512x512", Type: "image/png", Purpose: "maskable"},
		},
	})
	return func(c *echo.Context) error {
		if err != nil {
			return err
		}
		c.Response().Header().Set("Cache-Control", "no-cache")
		return c.Blob(http.StatusOK, "application/manifest+json", body)
	}
}

// viteEntry is the part of a Vite manifest entry that names output files.
type viteEntry struct {
	File   string   `json:"file"`
	CSS    []string `json:"css"`
	Assets []string `json:"assets"`
}

// ServiceWorker serves /sw.js. build is rooted where manifest.json lives and
// assets is rooted at the pwa directory (offline page and icons). Both are
// read once, here. A manifest that cannot be read or parsed makes every
// request fail with that error.
func ServiceWorker(build, assets fs.FS) echo.HandlerFunc {
	body, err := renderServiceWorker(build, assets)
	return func(c *echo.Context) error {
		if err != nil {
			return err
		}
		c.Response().Header().Set("Cache-Control", "no-cache")
		return c.Blob(http.StatusOK, "text/javascript; charset=utf-8", body)
	}
}

func renderServiceWorker(build, assets fs.FS) ([]byte, error) {
	urls := map[string]struct{}{}
	for _, name := range pwaFiles {
		urls["/pwa/"+name] = struct{}{}
	}

	name := cachePrefix
	h := sha256.New()
	raw, err := fs.ReadFile(build, "manifest.json")
	switch {
	case errors.Is(err, fs.ErrNotExist):
		// No build yet (dev): nothing from the build is precached.
		name += "dev-"
	case err != nil:
		return nil, fmt.Errorf("read vite manifest: %w", err)
	default:
		var entries map[string]viteEntry
		if err := json.Unmarshal(raw, &entries); err != nil {
			return nil, fmt.Errorf("parse vite manifest: %w", err)
		}
		for _, e := range entries {
			for _, f := range slices.Concat([]string{e.File}, e.CSS, e.Assets) {
				if f != "" {
					urls["/build/"+strings.TrimPrefix(path.Clean("/"+f), "/")] = struct{}{}
				}
			}
		}
		h.Write(raw)
	}

	// WalkDir visits files in lexical order, so the hash is stable.
	err = fs.WalkDir(assets, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := fs.ReadFile(assets, p)
		if err != nil {
			return err
		}
		h.Write([]byte(p))
		h.Write([]byte{0})
		h.Write(b)
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("read pwa files: %w", err)
	}

	list := make([]string, 0, len(urls))
	for u := range urls {
		list = append(list, u)
	}
	slices.Sort(list)

	data := map[string]string{}
	for k, v := range map[string]any{
		"Cache":    name + hex.EncodeToString(h.Sum(nil))[:16],
		"Prefix":   cachePrefix,
		"Precache": list,
		"Offline":  OfflineURL,
	} {
		j, err := json.Marshal(v)
		if err != nil {
			return nil, err
		}
		data[k] = string(j)
	}
	var out strings.Builder
	if err := swTemplate.Execute(&out, data); err != nil {
		return nil, fmt.Errorf("render service worker: %w", err)
	}
	return []byte(out.String()), nil
}
