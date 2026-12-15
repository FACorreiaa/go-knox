package pwa_test

import (
	"encoding/json"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/labstack/echo/v5"

	"app/handlers/pwa"
	"app/public"
)

const builtManifest = `{"resources/js/app.tsx":{"file":"assets/app-a.js","css":["assets/app-b.css"],"imports":["_v.js"]},
 "_v.js":{"file":"assets/v-c.js"},
 "resources/js/pages/Dashboard.tsx":{"file":"assets/Dashboard-d.js","isDynamicEntry":true,"assets":["assets/f-e.woff2"]}}`

func assets(offline string) fstest.MapFS {
	return fstest.MapFS{
		"offline.html":          {Data: []byte(offline)},
		"icon-192.png":          {Data: []byte("a")},
		"icon-512.png":          {Data: []byte("b")},
		"icon-maskable-512.png": {Data: []byte("c")},
		"apple-touch-icon.png":  {Data: []byte("d")},
	}
}

func serve(t *testing.T, h echo.HandlerFunc) *httptest.ResponseRecorder {
	t.Helper()
	e := echo.New()
	e.GET("/x", h)
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/x", nil))
	return rec
}

func build(manifest string) fstest.MapFS {
	if manifest == "" {
		return fstest.MapFS{}
	}
	return fstest.MapFS{"manifest.json": {Data: []byte(manifest)}}
}

var cacheRe = regexp.MustCompile(`goknox-pwa-(dev-)?[0-9a-f]{16}`)

func cacheName(t *testing.T, body string) string {
	t.Helper()
	m := cacheRe.FindString(body)
	if m == "" {
		t.Fatalf("no cache name in:\n%s", body)
	}
	return m
}

func TestManifest(t *testing.T) {
	rec := serve(t, pwa.Manifest("My App"))
	if rec.Code != 200 {
		t.Fatalf("status %d", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/manifest+json" {
		t.Errorf("Content-Type %q", ct)
	}
	if cc := rec.Header().Get("Cache-Control"); cc != "no-cache" {
		t.Errorf("Cache-Control %q", cc)
	}
	var m struct {
		ShortName string `json:"short_name"`
		StartURL  string `json:"start_url"`
		Scope     string `json:"scope"`
		Display   string `json:"display"`
		Icons     []struct {
			Src     string `json:"src"`
			Purpose string `json:"purpose"`
		} `json:"icons"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &m); err != nil {
		t.Fatal(err)
	}
	var raw map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &raw)
	if raw["name"] != "My App" || m.ShortName != "My App" {
		t.Errorf("names: %v", raw)
	}
	if m.StartURL != "/" || m.Scope != "/" || m.Display != "standalone" {
		t.Errorf("start/scope/display: %+v", m)
	}
	if len(m.Icons) != 3 {
		t.Fatalf("icons: %+v", m.Icons)
	}
	for i, want := range []string{"/pwa/icon-192.png", "/pwa/icon-512.png", "/pwa/icon-maskable-512.png"} {
		if m.Icons[i].Src != want {
			t.Errorf("icon %d: %q, want %q", i, m.Icons[i].Src, want)
		}
	}
	if m.Icons[2].Purpose != "maskable" {
		t.Errorf("maskable purpose: %q", m.Icons[2].Purpose)
	}
}

func TestServiceWorkerListsBuiltAssets(t *testing.T) {
	rec := serve(t, pwa.ServiceWorker(build(builtManifest), assets("x")))
	if rec.Code != 200 {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "text/javascript; charset=utf-8" {
		t.Errorf("Content-Type %q", ct)
	}
	if cc := rec.Header().Get("Cache-Control"); cc != "no-cache" {
		t.Errorf("Cache-Control %q", cc)
	}
	body := rec.Body.String()
	for _, u := range []string{
		"/build/assets/app-a.js", "/build/assets/app-b.css", "/build/assets/v-c.js",
		"/build/assets/Dashboard-d.js", "/build/assets/f-e.woff2",
		"/pwa/offline.html", "/pwa/icon-192.png", "/pwa/icon-512.png",
		"/pwa/icon-maskable-512.png", "/pwa/apple-touch-icon.png",
	} {
		// The offline page is named twice on purpose: in PRECACHE and OFFLINE_URL.
		want := 1
		if u == "/pwa/offline.html" {
			want = 2
		}
		if n := strings.Count(body, `"`+u+`"`); n != want {
			t.Errorf("%s appears %d times, want %d", u, n, want)
		}
	}
	if !cacheRe.MatchString(body) || strings.Contains(body, "goknox-pwa-dev-") {
		t.Errorf("want a hashed cache name")
	}
}

func TestServiceWorkerCacheNameFollowsManifest(t *testing.T) {
	get := func(m string) string {
		return cacheName(t, serve(t, pwa.ServiceWorker(build(m), assets("x"))).Body.String())
	}
	a, b := get(builtManifest), get(strings.ReplaceAll(builtManifest, "app-a", "app-z"))
	if a == b {
		t.Errorf("different manifests share cache name %s", a)
	}
	if a != get(builtManifest) {
		t.Errorf("same manifest, different cache name")
	}
}

func TestServiceWorkerCacheNameFollowsPWAFiles(t *testing.T) {
	get := func(a fstest.MapFS) string {
		return cacheName(t, serve(t, pwa.ServiceWorker(build(builtManifest), a)).Body.String())
	}
	if get(assets("one")) == get(assets("two")) {
		t.Errorf("offline page change kept the cache name")
	}
	a := assets("one")
	a["icon-512.png"] = &fstest.MapFile{Data: []byte("changed")}
	if get(assets("one")) == get(a) {
		t.Errorf("icon change kept the cache name")
	}
}

func TestServiceWorkerWithoutBuild(t *testing.T) {
	rec := serve(t, pwa.ServiceWorker(build(""), assets("x")))
	if rec.Code != 200 {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	body := rec.Body.String()
	if !strings.Contains(cacheName(t, body), "goknox-pwa-dev-") {
		t.Errorf("want a dev cache name")
	}
	if strings.Contains(body, "/build/") {
		t.Errorf("no build, yet /build/ listed:\n%s", body)
	}
	if !strings.Contains(body, `"/pwa/offline.html"`) || !strings.Contains(body, `"/pwa/icon-192.png"`) {
		t.Errorf("offline page and icons missing")
	}
}

func TestServiceWorkerBadManifest(t *testing.T) {
	rec := serve(t, pwa.ServiceWorker(build("{"), assets("x")))
	if rec.Code != http.StatusInternalServerError {
		t.Errorf("status %d, want 500", rec.Code)
	}
}

func TestServiceWorkerDeletesOtherCaches(t *testing.T) {
	body := serve(t, pwa.ServiceWorker(build(builtManifest), assets("x"))).Body.String()
	if !strings.Contains(body, "caches.delete") {
		t.Errorf("no caches.delete")
	}
	var cacheLine string
	for _, l := range strings.Split(body, "\n") {
		if strings.HasPrefix(l, "const CACHE =") {
			cacheLine = l
		}
	}
	if !strings.Contains(cacheLine, cacheName(t, body)) {
		t.Errorf("const CACHE line %q lacks the cache name", cacheLine)
	}
	if !strings.Contains(body, `"goknox-pwa-"`) {
		t.Errorf("cleanup prefix missing")
	}
}

// Every /pwa/ URL the worker precaches must be a file the app serves.
func TestPrecachedPWAFilesExist(t *testing.T) {
	body := serve(t, pwa.ServiceWorker(build(builtManifest), assets("x"))).Body.String()
	m := regexp.MustCompile(`(?m)^const PRECACHE = (.*);$`).FindStringSubmatch(body)
	if m == nil {
		t.Fatalf("no PRECACHE in:\n%s", body)
	}
	var list []string
	if err := json.Unmarshal([]byte(m[1]), &list); err != nil {
		t.Fatal(err)
	}
	sub, err := fs.Sub(public.PWA, "pwa")
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, u := range list {
		name, ok := strings.CutPrefix(u, "/pwa/")
		if !ok {
			continue
		}
		n++
		if _, err := fs.Stat(sub, name); err != nil {
			t.Errorf("precached %s is not in public.PWA: %v", u, err)
		}
	}
	if n == 0 {
		t.Error("no /pwa/ URLs in PRECACHE")
	}
}

// The worker reads only its own version's cache: caches.match searches every
// cache, so a worker could serve another version's copy of a file.
func TestServiceWorkerReadsOnlyItsCache(t *testing.T) {
	body := serve(t, pwa.ServiceWorker(build(builtManifest), assets("x"))).Body.String()
	if strings.Contains(body, "caches.match(") {
		t.Errorf("the worker reads through caches.match, which searches every cache")
	}
	if !strings.Contains(body, "caches.open(CACHE).then((cache) => cache.match(") {
		t.Errorf("the worker does not look up its own CACHE")
	}
}
