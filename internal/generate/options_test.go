package generate

import (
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
		{name: "inertia", in: Options{Dir: "x", UI: "inertia"}, wantErr: `ui "inertia" arrives in phase 3`},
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
