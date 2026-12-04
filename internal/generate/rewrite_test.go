package generate

import (
	"strings"
	"testing"
)

func TestRewriteImports(t *testing.T) {
	in := `package main

import "app/models"

import (
	"fmt"
	"app/routes"
	h "app/handlers/welcome"
	"application/json"
)

var s = "app/readme"

// see "app/x"
`
	want := `package main

import "example.com/shop/models"

import (
	"fmt"
	"example.com/shop/routes"
	h "example.com/shop/handlers/welcome"
	"application/json"
)

var s = "app/readme"

// see "app/x"
`
	if got := string(RewriteImports([]byte(in), "example.com/shop")); got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestRewriteImportsBareApp(t *testing.T) {
	got := string(RewriteImports([]byte("import \"app\"\nimport (\n\t\"app\"\n)\n"), "x/y"))
	if got != "import \"x/y\"\nimport (\n\t\"x/y\"\n)\n" {
		t.Fatalf("got %q", got)
	}
}

func TestRewriteGoMod(t *testing.T) {
	in := "module app\n\ngo 1.26\n\nrequire example.com/app v1.0.0\n"
	want := "module example.com/shop\n\ngo 1.26\n\nrequire example.com/app v1.0.0\n"
	if got := string(RewriteGoMod([]byte(in), "example.com/shop")); got != want {
		t.Fatalf("got %q", got)
	}
}

func TestEnvValue(t *testing.T) {
	for in, want := range map[string]string{
		"shop":                 `shop`,
		"my-shop_2.0":          `my-shop_2.0`,
		"My Shop":              `'My Shop'`,
		`My "Shop"`:            `'My "Shop"'`,
		`Cost $HOME #1 \n`:     `'Cost $HOME #1 \n'`,
		`Bob's "Shop" $X \ ok`: `"Bob's \"Shop\" \$X \\ ok"`,
	} {
		if got := envValue(in); got != want {
			t.Errorf("envValue(%q) = %s, want %s", in, got, want)
		}
	}
}

func TestRewriteEnvExample(t *testing.T) {
	got := string(rewriteEnvExample([]byte("A=1\nAPP_NAME=App\nB=2\n"), `My "Shop"`))
	if want := "A=1\nAPP_NAME='My \"Shop\"'\nB=2\n"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestNPMName(t *testing.T) {
	for in, want := range map[string]string{
		"shop":                   "shop",
		`My "Shop"`:              "my-shop",
		"Foo~Bar.baz":            "foo~bar.baz",
		"_private":               "private",
		".hidden-":               "hidden",
		"Café  Ünï":              "caf-n",
		`"""`:                    "app",
		"":                       "app",
		strings.Repeat("a", 300): strings.Repeat("a", 214),
	} {
		if got := npmName(in); got != want {
			t.Errorf("npmName(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestRewritePackageJSON(t *testing.T) {
	in := "{\n  \"name\": \"app\",\n  \"private\": true,\n  \"dependencies\": {\"name\": \"x\"}\n}\n"
	got := string(rewritePackageJSON([]byte(in), `My "Shop"`))
	want := "{\n  \"name\": \"my-shop\",\n  \"private\": true,\n  \"dependencies\": {\"name\": \"x\"}\n}\n"
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestRewritePackageLock(t *testing.T) {
	in := `{
  "name": "app",
  "lockfileVersion": 3,
  "packages": {
    "": {
      "name": "app",
      "dependencies": {}
    },
    "node_modules/vite": {
      "name": "@voidzero-dev/vite-plus-core",
      "version": "8.4.0"
    }
  }
}
`
	want := strings.ReplaceAll(in, `"name": "app"`, `"name": "my-shop"`)
	if got := string(rewritePackageLock([]byte(in), "My Shop")); got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestRewriteReadmeTitle(t *testing.T) {
	got := string(rewriteReadme([]byte("# App\n\nGo + Echo.\n# App\n"), `My "Shop"`))
	if want := "# My \"Shop\"\n\nGo + Echo.\n# App\n"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}
