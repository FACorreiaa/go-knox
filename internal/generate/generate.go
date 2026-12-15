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

// RunArchives generates from the given template and overlay archives instead
// of the embedded ones. It is the entry point of the internal/materialize dev
// tool and bypasses CheckUI (see Options.devUI), so a ui overlay that the CLI
// does not offer yet (a new one in development, or a test fixture) can be
// generated; the UI must still be a single path segment. Every other option
// is validated as by Run.
func RunArchives(opts Options, templ, overlays []byte, out io.Writer) error {
	opts.devUI = true
	return runFrom(opts, templ, overlays, out)
}

// overlayPrefixes lists the overlay archive prefixes runFrom applies, in
// order: ui (none for templ, which is the base), ssr, then pwa (shared, then
// the ui's own). The Caddy files and docs/deploy.md are in the base.
// This is the one place the order lives.
func overlayPrefixes(o Options) []string {
	var p []string
	if o.UI != "templ" {
		p = append(p, "ui/"+o.UI+"/")
	}
	if o.SSR {
		p = append(p, "ssr/")
	}
	if o.PWA {
		p = append(p, "pwa/shared/", "pwa/"+o.UI+"/")
	}
	return p
}

// runFrom is the testable core of Run: archives are passed in and the
// next-steps text goes to out.
// CheckTarget returns an error unless dir is missing or an empty directory,
// the only targets generation accepts.
func CheckTarget(dir string) error {
	target, err := filepath.Abs(dir)
	if err != nil {
		return fmt.Errorf("resolve target directory: %w", err)
	}
	_, err = targetState(target, dir)
	return err
}

// targetState reports whether target is an existing empty directory, and
// errors if it exists and is anything else. dir is the name for messages.
func targetState(target, dir string) (emptyDir bool, err error) {
	ents, rerr := os.ReadDir(target)
	if rerr == nil {
		if len(ents) > 0 {
			return false, fmt.Errorf("target %q exists and is not empty", dir)
		}
		return true, nil
	}
	if !errors.Is(rerr, fs.ErrNotExist) {
		// exists but is not a readable directory (e.g. a file)
		if _, serr := os.Stat(target); serr == nil {
			return false, fmt.Errorf("target %q exists and is not empty", dir)
		}
	}
	return false, nil
}

func runFrom(o Options, templ, overlays []byte, out io.Writer) (err error) {
	if err := o.Validate(); err != nil {
		return err
	}
	target, err := filepath.Abs(o.Dir)
	if err != nil {
		return fmt.Errorf("resolve target directory: %w", err)
	}
	emptyDir, err := targetState(target, o.Dir)
	if err != nil {
		return err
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
		// After a successful fill of an existing dir tmp is empty; after a
		// successful rename it no longer exists. Either way this is safe.
		if err != nil || emptyDir {
			os.RemoveAll(tmp)
		}
	}()

	if err = extract(templ, tmp, ""); err != nil {
		return fmt.Errorf("unpack template: %w", err)
	}
	// Each overlay first deletes what its remove manifest lists, then adds its
	// files; a later overlay wins on a file both write.
	for _, prefix := range overlayPrefixes(o) {
		if err = applyRemoveManifest(overlays, tmp, prefix); err != nil {
			return err
		}
		if err = extract(overlays, tmp, prefix); err != nil {
			return fmt.Errorf("apply overlay %s: %w", strings.TrimSuffix(prefix, "/"), err)
		}
	}
	// Rewrite last, so overlay files get the module and app name too.
	if err = rewriteTree(tmp, o); err != nil {
		return fmt.Errorf("rewrite project: %w", err)
	}

	if emptyDir {
		// The target may be the user's cwd (`goknox new .`): fill it in place
		// and leave the directory itself alone.
		if err = moveEntries(tmp, target); err != nil {
			return fmt.Errorf("move project into place: %w", err)
		}
	} else {
		if err = os.Rename(tmp, target); err != nil {
			return fmt.Errorf("move project into place: %w", err)
		}
		// 0755 like the rest of the tree (MkdirTemp creates 0700).
		_ = os.Chmod(target, 0o755)
	}

	fmt.Fprintf(out, "Created %s\n\nNext steps:\n", o.Dir)
	if filepath.Clean(o.Dir) != "." {
		fmt.Fprintf(out, "  cd %s\n", o.Dir)
	}
	fmt.Fprint(out, "  cp .env.example .env\n  docker compose up -d db\n  npm install\n  go tool templ generate\n  go run . migrate\n  npm run dev\n")
	return nil
}

// moveEntries renames every top-level entry of src into dst. If one fails,
// the entries already moved are removed so dst is left as it was (empty).
func moveEntries(src, dst string) error {
	ents, err := os.ReadDir(src)
	if err != nil {
		return err
	}
	var moved []string
	for _, e := range ents {
		to := filepath.Join(dst, e.Name())
		if err := os.Rename(filepath.Join(src, e.Name()), to); err != nil {
			for _, m := range moved {
				os.RemoveAll(m)
			}
			return err
		}
		moved = append(moved, to)
	}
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
		if rel == "." || prefix != "" && rel == removeManifest {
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

// rewriteTree applies the module/app-name rewrites to the assembled project
// (template plus overlays).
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
		case name == "package-lock.json" && filepath.Dir(p) == root:
			fn = func(b []byte) []byte { return rewritePackageLock(b, o.AppName) }
		case name == "README.md" && filepath.Dir(p) == root:
			fn = func(b []byte) []byte { return rewriteReadme(b, o.AppName) }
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
