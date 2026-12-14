package services

import (
	"crypto/md5"
	"encoding/hex"
	"html/template"
	"io/fs"
	"log/slog"

	"github.com/romsar/gonertia/v3"

	"app/internal/inertiaflash"
	"app/public"
	"app/views"
)

// UI holds what the user interface adds to the services. This is the Inertia
// UI's file.
type UI struct {
	// Inertia renders pages through the root template views/app.html. Mount
	// its middleware only through web.Inertia, never echo.WrapMiddleware.
	Inertia *gonertia.Inertia
	// Version is the asset version Inertia sends as page.version and
	// compares with a visit's X-Inertia-Version: the MD5 of the build's
	// manifest.json, or "" before the first build.
	Version string
}

// newUI builds the UI services. New calls it last, so every other field is
// set. It panics only on a programmer error: a root template that does not
// parse.
func newUI(s *Services) UI {
	manifest, _ := fs.ReadFile(public.Build, "manifest.json") // nil before the first build: no version
	return buildUI(s, manifest)
}

// WithInertiaVersion returns a function that rebuilds s.UI with the MD5 of v
// as its asset version instead of the manifest's. Tests use it, since they
// run before `vp build` and the version would otherwise be "". Apply it
// before the server is built:
//
//	tests.New(t, tests.WithServices(services.WithInertiaVersion("v1")))
func WithInertiaVersion(v string) func(*Services) {
	return func(s *Services) { s.UI = buildUI(s, []byte(v)) }
}

// buildUI builds the Inertia instance, with the MD5 of versionSource as the
// asset version, or none when it is empty.
func buildUI(s *Services, versionSource []byte) UI {
	// Parsed here, not lazily by gonertia on the first full page load: that
	// lazy build is not safe for concurrent requests, and a broken template
	// should fail at startup.
	// vite reads s.Vite on each render, as the Templ layout does, so a
	// helper swapped in after New (tests do) is the one used.
	vite := func(entries ...string) template.HTML { return s.Vite.Tags(entries...) }
	root := template.Must(template.New("app").
		Funcs(template.FuncMap{"vite": vite}).
		Parse(views.AppHTML))
	// The head tags --pwa adds; empty in the base app.
	template.Must(root.New("head_extras").Parse(views.HeadExtrasHTML))
	opts := []gonertia.Option{
		gonertia.WithFlashProvider(inertiaflash.New(s.Sessions)),
		gonertia.WithLogger(slog.NewLogLogger(s.Log.Handler(), slog.LevelWarn)),
	}
	opts = append(opts, ssrOptions(s)...)
	var version string
	if len(versionSource) > 0 {
		// gonertia stores the MD5 hex of the string it is given; Version
		// holds the same value, since gonertia has no getter for it.
		sum := md5.Sum(versionSource)
		version = hex.EncodeToString(sum[:])
		opts = append(opts, gonertia.WithVersion(string(versionSource)))
	}
	i, err := gonertia.NewFromTemplate(root, opts...)
	if err != nil {
		panic("services: inertia: " + err.Error())
	}
	i.ShareTemplateData("appName", s.Config.AppName)
	return UI{Inertia: i, Version: version}
}
