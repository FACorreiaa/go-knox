package generate

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/FACorreiaa/go-knox/internal/assets"
)

// Run generates a project described by opts into opts.Dir and prints next steps.
func Run(opts Options) error {
	return runFrom(opts, assets.Templ, assets.Overlays, os.Stdout)
}

// runFrom is the testable core of Run: archives are passed in and the
// next-steps text goes to out.
func runFrom(o Options, templ, overlays []byte, out io.Writer) (err error) {
	if err := o.Validate(); err != nil {
		return err
	}
	target := filepath.Clean(o.Dir)
	emptyDir := false
	if ents, rerr := os.ReadDir(target); rerr == nil {
		if len(ents) > 0 {
			return fmt.Errorf("target %q exists and is not empty", o.Dir)
		}
		emptyDir = true
	} else if !errors.Is(rerr, fs.ErrNotExist) {
		// exists but is not a readable directory (e.g. a file)
		if _, serr := os.Stat(target); serr == nil {
			return fmt.Errorf("target %q exists and is not empty", o.Dir)
		}
	}

	parent := filepath.Dir(target)
	if err := os.MkdirAll(parent, 0o755); err != nil {
		return fmt.Errorf("create parent directory: %w", err)
	}
	tmp, err := os.MkdirTemp(parent, ".goknox-")
	if err != nil {
		return fmt.Errorf("create temp directory: %w", err)
	}
	defer func() {
		if err != nil {
			os.RemoveAll(tmp)
		}
	}()

	if err = extract(templ, tmp, ""); err != nil {
		return fmt.Errorf("unpack template: %w", err)
	}
	if err = rewriteTree(tmp, o); err != nil {
		return fmt.Errorf("rewrite template: %w", err)
	}
	for _, prefix := range []string{"proxy/" + o.Proxy + "/", "deploy/" + o.Deploy + "/"} {
		if err = extract(overlays, tmp, prefix); err != nil {
			return fmt.Errorf("apply overlay %s: %w", strings.TrimSuffix(prefix, "/"), err)
		}
	}

	if emptyDir {
		if err = os.Remove(target); err != nil {
			return fmt.Errorf("remove empty target: %w", err)
		}
	}
	if err = os.Rename(tmp, target); err != nil {
		return fmt.Errorf("move project into place: %w", err)
	}
	// 0755 like the rest of the tree (MkdirTemp creates 0700).
	_ = os.Chmod(target, 0o755)

	fmt.Fprintf(out, "Created %s\n\nNext steps:\n  cd %s\n  cp .env.example .env\n  docker compose up -d db\n  npm install\n  go tool templ generate\n  go run . migrate\n  npm run dev\n", o.Dir, o.Dir)
	return nil
}

// safeRel cleans an archive entry name and rejects absolute or escaping paths.
func safeRel(name string) (string, bool) {
	if name == "" || strings.HasPrefix(name, "/") || strings.Contains(name, "\\") {
		return "", false
	}
	for _, seg := range strings.Split(name, "/") {
		if seg == ".." {
			return "", false
		}
	}
	return path.Clean(name), true
}

// extract unpacks the tar.gz archive into dst. If prefix is non-empty only
// entries under it are extracted, with the prefix stripped.
func extract(archive []byte, dst, prefix string) error {
	zr, err := gzip.NewReader(bytes.NewReader(archive))
	if err != nil {
		return err
	}
	defer zr.Close()
	tr := tar.NewReader(zr)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		rel, ok := safeRel(hdr.Name)
		if !ok {
			return fmt.Errorf("unsafe archive entry %q", hdr.Name)
		}
		if prefix != "" {
			if !strings.HasPrefix(rel+"/", prefix) || rel+"/" == prefix {
				continue
			}
			rel = strings.TrimPrefix(rel, prefix)
		}
		if rel == "." {
			continue
		}
		full := filepath.Join(dst, filepath.FromSlash(rel))
		switch hdr.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(full, 0o755); err != nil {
				return err
			}
		case tar.TypeReg:
			if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
				return err
			}
			f, err := os.OpenFile(full, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, fs.FileMode(hdr.Mode).Perm())
			if err != nil {
				return err
			}
			if _, err := io.Copy(f, tr); err != nil {
				f.Close()
				return err
			}
			if err := f.Close(); err != nil {
				return err
			}
		}
	}
}

// rewriteTree applies the module/app-name rewrites to the unpacked template.
func rewriteTree(root string, o Options) error {
	return filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		var fn func([]byte) []byte
		switch name := d.Name(); {
		case name == "go.mod" && filepath.Dir(p) == root:
			fn = func(b []byte) []byte { return RewriteGoMod(b, o.Module) }
		case strings.HasSuffix(name, ".go"), strings.HasSuffix(name, ".templ"):
			fn = func(b []byte) []byte { return RewriteImports(b, o.Module) }
		case name == ".env.example" && filepath.Dir(p) == root:
			fn = func(b []byte) []byte { return rewriteEnvExample(b, o.AppName) }
		case name == "package.json" && filepath.Dir(p) == root:
			fn = func(b []byte) []byte { return rewritePackageJSON(b, o.AppName) }
		default:
			return nil
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		nb := fn(b)
		if bytes.Equal(b, nb) {
			return nil
		}
		return os.WriteFile(p, nb, 0o644)
	})
}
