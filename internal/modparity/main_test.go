package main

import (
	"strings"
	"testing"
)

const base = `module app

go 1.26.10

require (
	example.com/a v1.0.0
	example.com/b v1.2.0
)

require example.com/c v0.1.0 // indirect
`

func TestDiffSame(t *testing.T) {
	other := `module app

go 1.26.10

require (
	example.com/a v1.0.0
	example.com/b v1.2.0
	example.com/extra/v3 v3.0.0
)

require example.com/c v0.1.0 // indirect
`
	got, err := diff([]byte(base), []byte(other))
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 0 {
		t.Fatalf("want no differences, got %q", got)
	}
}

func TestDiffListsDifferences(t *testing.T) {
	other := `module app

require (
	example.com/a v1.0.1
	example.com/c v0.1.0 // indirect
)
`
	got, err := diff([]byte(base), []byte(other))
	if err != nil {
		t.Fatal(err)
	}
	want := "example.com/a v1.0.0 != v1.0.1; example.com/b v1.2.0 != missing"
	if strings.Join(got, "; ") != want {
		t.Fatalf("got %q, want %q", strings.Join(got, "; "), want)
	}
}

func TestDiffBadFile(t *testing.T) {
	if _, err := diff([]byte("require (\n"), []byte(base)); err == nil {
		t.Fatal("want a parse error")
	}
}
