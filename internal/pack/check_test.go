package pack

import (
	"bytes"
	"compress/gzip"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func packBytes(t *testing.T, dir string) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := Pack(dir, &buf, DefaultExclude); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestDiffSameContentDifferentCompression(t *testing.T) {
	dir := makeTree(t)
	a := packBytes(t, dir)
	// Recompress the same tar stream at another level: bytes differ, contents match.
	zr, err := gzip.NewReader(bytes.NewReader(a))
	if err != nil {
		t.Fatal(err)
	}
	var raw bytes.Buffer
	if _, err := raw.ReadFrom(zr); err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	zw, _ := gzip.NewWriterLevel(&b, gzip.BestSpeed)
	zw.Write(raw.Bytes())
	zw.Close()
	if bytes.Equal(a, b.Bytes()) {
		t.Fatal("test setup: expected different compressed bytes")
	}
	d, err := Diff(a, b.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	if d != nil {
		t.Fatalf("want no diff, got %v", d)
	}
}

func TestDiffReportsChanges(t *testing.T) {
	dir := makeTree(t)
	before := packBytes(t, dir)
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte("changed"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "new.go"), []byte("new"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(dir, "go.mod")); err != nil {
		t.Fatal(err)
	}
	d, err := Diff(before, packBytes(t, dir))
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"- go.mod", "~ main.go", "+ new.go"}
	if !reflect.DeepEqual(d, want) {
		t.Fatalf("got %v want %v", d, want)
	}
}

func TestDiffRejectsGarbage(t *testing.T) {
	if _, err := Diff([]byte("not gzip"), packBytes(t, makeTree(t))); err == nil {
		t.Fatal("want error for unreadable archive")
	}
}
