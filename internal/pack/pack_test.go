package pack

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"io"
	"os"
	"os/exec"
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
		".env.example", ".env.local", ".env.production", "deploy/certs/site.pem",
		"deploy/certs/site.key", ".DS_Store", "views/.DS_Store",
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
		".env.example", ".gitignore", "deploy/", "deploy/certs/", "go.mod", "main.go",
		"public/", "public/app.css", "public/build/", "public/build/.gitkeep",
		"storage/", "storage/framework/", "storage/framework/keep.txt", "views/",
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

// A file with its owner execute bit set (a script such as scripts/ssr-dev.sh)
// is packed as 0755, so generate extracts it executable; every other file
// is 0644, whatever its other bits.
func TestPackKeepsExecutableBit(t *testing.T) {
	dir := t.TempDir()
	for name, mode := range map[string]os.FileMode{"run.sh": 0o700, "group.sh": 0o650, "plain.txt": 0o666} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(name), mode); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(filepath.Join(dir, name), mode); err != nil { // umask-proof
			t.Fatal(err)
		}
	}
	var buf bytes.Buffer
	if err := Pack(dir, &buf, nil); err != nil {
		t.Fatal(err)
	}
	_, hs := readTar(t, buf.Bytes())
	want := map[string]int64{"run.sh": 0o755, "group.sh": 0o644, "plain.txt": 0o644}
	for _, h := range hs {
		if h.Mode != want[h.Name] {
			t.Errorf("%s: mode %o want %o", h.Name, h.Mode, want[h.Name])
		}
	}
}

func git(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+os.DevNull)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

// gitTree is a repo whose src/ holds tracked, ignored and untracked files.
func gitTree(t *testing.T) (repo string) {
	t.Helper()
	repo = t.TempDir()
	for f, c := range map[string]string{
		"top.txt":         "outside src",
		"src/.gitignore":  "*.log\n",
		"src/a.txt":       "a",
		"src/sub/b.txt":   "b",
		"src/debug.log":   "ignored",
		"src/stray.txt":   "untracked",
		"src/new/c.txt":   "untracked",
		"src/.env.local":  "untracked but excluded by DefaultExclude",
		"src/removed.txt": "tracked, then deleted from the working tree",
	} {
		p := filepath.Join(repo, filepath.FromSlash(f))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(c), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	git(t, repo, "init", "-q")
	git(t, repo, "add", "top.txt", "src/.gitignore", "src/a.txt", "src/sub/b.txt", "src/removed.txt")
	if err := os.Remove(filepath.Join(repo, "src", "removed.txt")); err != nil {
		t.Fatal(err)
	}
	return repo
}

func TestGitFiles(t *testing.T) {
	src := filepath.Join(gitTree(t), "src")
	tracked, untracked, err := GitFiles(src)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{".gitignore", "a.txt", "removed.txt", "sub/b.txt"}; !reflect.DeepEqual(tracked, want) {
		t.Errorf("tracked = %v, want %v", tracked, want)
	}
	if want := []string{".env.local", "new/c.txt", "stray.txt"}; !reflect.DeepEqual(untracked, want) {
		t.Errorf("untracked = %v, want %v", untracked, want)
	}
}

func TestPackOnlyTracked(t *testing.T) {
	src := filepath.Join(gitTree(t), "src")
	tracked, _, err := GitFiles(src)
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := Pack(src, &buf, OnlyFiles(tracked, DefaultExclude)); err != nil {
		t.Fatal(err)
	}
	_, hs := readTar(t, buf.Bytes())
	var got []string
	for _, h := range hs {
		got = append(got, h.Name)
	}
	if want := []string{".gitignore", "a.txt", "sub/", "sub/b.txt"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v want %v", got, want)
	}
}
