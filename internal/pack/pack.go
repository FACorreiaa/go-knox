// Package pack builds reproducible tar.gz archives of a directory tree.
package pack

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// DefaultExclude reports whether rel (slash-separated, relative to the pack
// root) is left out of the archive. It excludes node_modules/, tmp/, .git/,
// storage/framework/air*, *_templ.go, .env and .env.* except .env.example,
// *.pem, *.key, .DS_Store, public/build/* except public/build/.gitkeep, and
// public/hot. It is a backstop: make pack also packs only git-tracked files.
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
	if strings.HasSuffix(base, "_templ.go") || base == ".env" || base == ".DS_Store" {
		return true
	}
	if !isDir && strings.HasPrefix(base, ".env.") && base != ".env.example" {
		return true
	}
	if !isDir && (strings.HasSuffix(base, ".pem") || strings.HasSuffix(base, ".key")) {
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

// GitFiles lists the files under srcDir that git tracks, and the untracked
// files it does not ignore, as sorted slash paths relative to srcDir.
func GitFiles(srcDir string) (tracked, untracked []string, err error) {
	if tracked, err = gitList(srcDir, "--cached"); err != nil {
		return nil, nil, err
	}
	if untracked, err = gitList(srcDir, "--others", "--exclude-standard"); err != nil {
		return nil, nil, err
	}
	return tracked, untracked, nil
}

func gitList(dir string, args ...string) ([]string, error) {
	cmd := exec.Command("git", append([]string{"-C", dir, "ls-files", "-z"}, args...)...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("git ls-files in %s: %v: %s", dir, err, strings.TrimSpace(stderr.String()))
	}
	var files []string
	for _, f := range strings.Split(string(out), "\x00") {
		if f != "" {
			files = append(files, f)
		}
	}
	sort.Strings(files)
	return files, nil
}

// OnlyFiles returns an exclude func for Pack that keeps only the listed files
// (slash paths relative to the pack root) and the directories above them,
// then also applies next, which may be nil. Listed files missing from disk
// are simply not packed.
func OnlyFiles(files []string, next func(rel string, isDir bool) bool) func(rel string, isDir bool) bool {
	keep := map[string]bool{}
	dirs := map[string]bool{}
	for _, f := range files {
		keep[f] = true
		for d := path.Dir(f); d != "."; d = path.Dir(d) {
			dirs[d] = true
		}
	}
	return func(rel string, isDir bool) bool {
		if isDir && !dirs[rel] || !isDir && !keep[rel] {
			return true
		}
		return next != nil && next(rel, isDir)
	}
}

// Pack writes srcDir as a reproducible tar.gz to w: entries sorted by path,
// zero mtimes, uid/gid 0, mode 0644 for files (0755 when the owner execute
// bit is set, as for a script) and 0755 for dirs, and a gzip header with no
// name and zero mtime. exclude may be nil.
func Pack(srcDir string, w io.Writer, exclude func(rel string, isDir bool) bool) error {
	type entry struct {
		rel   string
		isDir bool
		exec  bool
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
		exec := false
		if !d.IsDir() {
			info, err := d.Info()
			if err != nil {
				return err
			}
			exec = info.Mode().Perm()&0o100 != 0
		}
		entries = append(entries, entry{rel, d.IsDir(), exec})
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
		if e.exec {
			h.Mode = 0o755
		}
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
