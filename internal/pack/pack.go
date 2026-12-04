// Package pack builds reproducible tar.gz archives of a directory tree.
package pack

import (
	"archive/tar"
	"compress/gzip"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// DefaultExclude reports whether rel (slash-separated, relative to the pack
// root) is left out of the archive. It excludes node_modules/, tmp/, .git/,
// storage/framework/air*, *_templ.go, .env, public/build/* except
// public/build/.gitkeep, and public/hot.
func DefaultExclude(rel string, isDir bool) bool {
	base := path.Base(rel)
	if isDir {
		switch base {
		case "node_modules", "tmp", ".git":
			return true
		}
	}
	if path.Dir(rel) == "storage/framework" && strings.HasPrefix(base, "air") {
		return true
	}
	if strings.HasSuffix(base, "_templ.go") || base == ".env" {
		return true
	}
	if rel == "public/hot" {
		return true
	}
	if path.Dir(rel) == "public/build" && base != ".gitkeep" {
		return true
	}
	return false
}

// Pack writes srcDir as a reproducible tar.gz to w: entries sorted by path,
// zero mtimes, uid/gid 0, mode 0644 (files) / 0755 (dirs), and a gzip header
// with no name and zero mtime. exclude may be nil.
func Pack(srcDir string, w io.Writer, exclude func(rel string, isDir bool) bool) error {
	type entry struct {
		rel   string
		isDir bool
	}
	var entries []entry
	err := filepath.WalkDir(srcDir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if p == srcDir {
			return nil
		}
		r, err := filepath.Rel(srcDir, p)
		if err != nil {
			return err
		}
		rel := filepath.ToSlash(r)
		if exclude != nil && exclude(rel, d.IsDir()) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if !d.IsDir() && !d.Type().IsRegular() {
			return fmt.Errorf("pack: %s is not a regular file or directory", rel)
		}
		entries = append(entries, entry{rel, d.IsDir()})
		return nil
	})
	if err != nil {
		return err
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].rel < entries[j].rel })

	zw, err := gzip.NewWriterLevel(w, gzip.BestCompression)
	if err != nil {
		return err
	}
	tw := tar.NewWriter(zw)
	epoch := time.Unix(0, 0)
	for _, e := range entries {
		h := &tar.Header{Name: e.rel, ModTime: epoch, Format: tar.FormatPAX}
		if e.isDir {
			h.Name += "/"
			h.Typeflag = tar.TypeDir
			h.Mode = 0o755
			if err := tw.WriteHeader(h); err != nil {
				return err
			}
			continue
		}
		data, err := os.ReadFile(filepath.Join(srcDir, filepath.FromSlash(e.rel)))
		if err != nil {
			return err
		}
		h.Typeflag = tar.TypeReg
		h.Mode = 0o644
		h.Size = int64(len(data))
		if err := tw.WriteHeader(h); err != nil {
			return err
		}
		if _, err := tw.Write(data); err != nil {
			return err
		}
	}
	if err := tw.Close(); err != nil {
		return err
	}
	return zw.Close()
}
