package generate

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestValidate(t *testing.T) {
	tests := []struct {
		name    string
		in      Options
		wantErr string // exact match unless contains is set
		contain bool
		want    Options
	}{
		{name: "defaults", in: Options{Dir: "shop"}, want: Options{Dir: "shop", Module: "shop", AppName: "shop", UI: "templ", Proxy: "caddy", Deploy: "hetzner"}},
		{name: "abs dir", in: Options{Dir: "/tmp/goknox-smoke"}, want: Options{Dir: "/tmp/goknox-smoke", Module: "goknox-smoke", AppName: "goknox-smoke", UI: "templ", Proxy: "caddy", Deploy: "hetzner"}},
		{name: "inertia", in: Options{Dir: "x", UI: "inertia"}, want: Options{Dir: "x", Module: "x", AppName: "x", UI: "inertia", Proxy: "caddy", Deploy: "hetzner"}},
		{name: "ssr with templ", in: Options{Dir: "x", UI: "templ", SSR: true}, wantErr: "--ssr needs --ui inertia", contain: true},
		{name: "ssr default ui", in: Options{Dir: "x", SSR: true}, wantErr: "--ssr needs --ui inertia", contain: true},
		{name: "ssr with inertia", in: Options{Dir: "x", UI: "inertia", SSR: true, PWA: true}, want: Options{Dir: "x", Module: "x", AppName: "x", UI: "inertia", Proxy: "caddy", Deploy: "hetzner", SSR: true, PWA: true}},
		{name: "nginx", in: Options{Dir: "x", Proxy: "nginx"}, wantErr: `proxy "nginx" arrives in phase 4`},
		{name: "k8s", in: Options{Dir: "x", Deploy: "k8s"}, wantErr: `deploy "k8s" arrives in phase 4`},
		{name: "aws", in: Options{Dir: "x", Deploy: "aws"}, wantErr: `deploy "aws" arrives in phase 4`},
		{name: "cloudflare", in: Options{Dir: "x", Deploy: "cloudflare"}, wantErr: `deploy "cloudflare" arrives in phase 4`},
		{name: "unknown ui", in: Options{Dir: "x", UI: "vue"}, wantErr: "unknown ui", contain: true},
		{name: "bad module space", in: Options{Dir: "x", Module: "My App"}, wantErr: "invalid module path", contain: true},
		{name: "bad module slash", in: Options{Dir: "x", Module: "foo bar/baz"}, wantErr: "invalid module path", contain: true},
		{name: "no dir", in: Options{}, wantErr: "target directory required"},
		{name: "quoted name", in: Options{Dir: "x", AppName: `My "Shop"`}, want: Options{Dir: "x", Module: "x", AppName: `My "Shop"`, UI: "templ", Proxy: "caddy", Deploy: "hetzner"}},
		{name: "name with newline", in: Options{Dir: "x", AppName: "My\nShop"}, wantErr: "invalid app name", contain: true},
		{name: "name with tab", in: Options{Dir: "x", AppName: "My\tShop"}, wantErr: "invalid app name", contain: true},
		{name: "name unrepresentable in .env", in: Options{Dir: "x", AppName: `Bob's "Shop"`}, wantErr: "invalid app name", contain: true},
		{name: "name ending in backslash", in: Options{Dir: "x", AppName: `Bob's \`}, wantErr: "invalid app name", contain: true},
		{name: "name ending in backslash, no quote", in: Options{Dir: "x", AppName: `Foo\`}, wantErr: "invalid app name", contain: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			o := tc.in
			err := o.Validate()
			if tc.wantErr != "" {
				if err == nil {
					t.Fatalf("want error %q, got nil", tc.wantErr)
				}
				if tc.contain && !strings.Contains(err.Error(), tc.wantErr) || !tc.contain && err.Error() != tc.wantErr {
					t.Fatalf("want error %q, got %q", tc.wantErr, err)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if o != tc.want {
				t.Fatalf("got %+v, want %+v", o, tc.want)
			}
		})
	}
}

func TestFieldChecks(t *testing.T) {
	tests := []struct {
		name    string
		check   func(string) error
		in      string
		wantErr string // exact; empty means accepted
	}{
		{"ui ok", CheckUI, "templ", ""},
		{"proxy ok", CheckProxy, "caddy", ""},
		{"deploy ok", CheckDeploy, "hetzner", ""},
		{"module ok", CheckModule, "example.com/shop", ""},
		{"app name ok", CheckAppName, "My Shop", ""},
		{"ui inertia", CheckUI, "inertia", ""},
		{"ui unknown", CheckUI, "vue", `unknown ui "vue"`},
		{"proxy nginx", CheckProxy, "nginx", `proxy "nginx" arrives in phase 4`},
		{"deploy k8s", CheckDeploy, "k8s", `deploy "k8s" arrives in phase 4`},
		{"module space", CheckModule, "My App", `invalid module path "My App": malformed import path "My App": invalid char ' '`},
		{"app name backslash", CheckAppName, `Foo\`, `invalid app name "Foo\\": ends with \, which .env cannot hold`},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.check(tc.in)
			switch {
			case tc.wantErr == "" && err != nil:
				t.Fatalf("want nil, got %v", err)
			case tc.wantErr != "" && err == nil:
				t.Fatalf("want error %q, got nil", tc.wantErr)
			case tc.wantErr != "" && err.Error() != tc.wantErr:
				t.Fatalf("got %q, want %q", err, tc.wantErr)
			}
		})
	}
}

func TestDirName(t *testing.T) {
	wd, err := filepath.Abs(".")
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct{ dir, want string }{
		{"shop", "shop"},
		{"/tmp/goknox-smoke", "goknox-smoke"},
		{"apps/shop/", "shop"},
		{".", filepath.Base(wd)},
	}
	for _, tc := range tests {
		got, err := DirName(tc.dir)
		if err != nil {
			t.Fatalf("DirName(%q): %v", tc.dir, err)
		}
		if got != tc.want {
			t.Fatalf("DirName(%q) = %q, want %q", tc.dir, got, tc.want)
		}
		// Validate must derive its defaults the same way.
		o := Options{Dir: tc.dir}
		if err := o.Validate(); err != nil {
			t.Fatalf("Validate(%q): %v", tc.dir, err)
		}
		if o.Module != got || o.AppName != got {
			t.Fatalf("Validate(%q) derived module %q, name %q; DirName says %q", tc.dir, o.Module, o.AppName, got)
		}
	}
}

func TestCheckSSR(t *testing.T) {
	if err := CheckSSR("inertia", true); err != nil {
		t.Errorf("inertia+ssr: %v", err)
	}
	if err := CheckSSR("templ", false); err != nil {
		t.Errorf("templ without ssr: %v", err)
	}
	err := CheckSSR("templ", true)
	if err == nil || !strings.Contains(err.Error(), "--ssr needs --ui inertia") {
		t.Errorf("templ+ssr: got %v", err)
	}
}
