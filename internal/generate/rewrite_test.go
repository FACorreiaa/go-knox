package generate

import "testing"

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
