package pack

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

func makeTree(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	files := []string{
		"go.mod", ".gitignore", "main.go", "x_templ.go", "node_modules/a.js",
		"public/build/.gitkeep", "public/build/app.js", ".env",
		"public/hot", "public/app.css", ".git/HEAD", "tmp/main", "storage/framework/air.log",
		"storage/framework/air-queue/main", "storage/framework/keep.txt",
	}
	for _, f := range files {
		p := filepath.Join(dir, filepath.FromSlash(f))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("x "+f), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestPackDeterministic(t *testing.T) {
	dir := makeTree(t)
	var a, b bytes.Buffer
	if err := Pack(dir, &a, DefaultExclude); err != nil {
		t.Fatal(err)
	}
	later := time.Now().Add(48 * time.Hour)
	_ = filepath.WalkDir(dir, func(p string, _ os.DirEntry, err error) error {
		if err == nil {
			_ = os.Chtimes(p, later, later)
		}
		return nil
	})
	if err := Pack(dir, &b, DefaultExclude); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(a.Bytes(), b.Bytes()) {
		t.Fatal("archives differ")
	}
}

func readTar(t *testing.T, data []byte) (*gzip.Reader, []*tar.Header) {
	t.Helper()
	zr, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	tr := tar.NewReader(zr)
	var hs []*tar.Header
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		hs = append(hs, h)
	}
	return zr, hs
}

func TestPackExcludes(t *testing.T) {
	var buf bytes.Buffer
	if err := Pack(makeTree(t), &buf, DefaultExclude); err != nil {
		t.Fatal(err)
	}
	_, hs := readTar(t, buf.Bytes())
	var got []string
	for _, h := range hs {
		got = append(got, h.Name)
	}
	want := []string{
		".gitignore", "go.mod", "main.go", "public/", "public/app.css", "public/build/",
		"public/build/.gitkeep", "storage/", "storage/framework/", "storage/framework/keep.txt",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v want %v", got, want)
	}
}

func TestPackHeaders(t *testing.T) {
	var buf bytes.Buffer
	if err := Pack(makeTree(t), &buf, DefaultExclude); err != nil {
		t.Fatal(err)
	}
	zr, hs := readTar(t, buf.Bytes())
	if !zr.ModTime.IsZero() || zr.Name != "" {
		t.Fatalf("gzip header not zeroed: %v %q", zr.ModTime, zr.Name)
	}
	for _, h := range hs {
		if h.ModTime.Unix() != 0 || h.Uid != 0 || h.Gid != 0 || h.Uname != "" || h.Gname != "" {
			t.Errorf("%s: bad header %+v", h.Name, h)
		}
		want := int64(0o644)
		if h.Typeflag == tar.TypeDir {
			want = 0o755
		}
		if h.Mode != want {
			t.Errorf("%s: mode %o want %o", h.Name, h.Mode, want)
		}
	}
}
