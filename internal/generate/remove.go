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
	"path/filepath"
	"strings"
)

// removeManifest is the file at the root of an overlay prefix that lists
// project paths the overlay deletes. It is applied before the overlay's files
// are extracted and is never copied into the project.
const removeManifest = ".goknox-remove"

// parseRemoveManifest returns the paths listed in a remove manifest: one per
// line, with everything from a # to the end of the line a comment, and
// surrounding space and blank lines ignored.
func parseRemoveManifest(b []byte) []string {
	var paths []string
	for _, l := range strings.Split(string(b), "\n") {
		if i := strings.IndexByte(l, '#'); i >= 0 {
			l = l[:i]
		}
		if l = strings.TrimSpace(l); l != "" {
			paths = append(paths, l)
		}
	}
	return paths
}

// applyRemoveManifest deletes from root every path listed in the overlay's
// remove manifest, if the overlay under prefix has one. A listed path that
// does not exist, or that is not a safe relative path below root, is an error.
func applyRemoveManifest(archive []byte, root, prefix string) error {
	b, ok, err := readEntry(archive, prefix+removeManifest)
	if err != nil || !ok {
		return err
	}
	name := strings.TrimSuffix(prefix, "/")
	for _, p := range parseRemoveManifest(b) {
		rel, ok := safeRel(p)
		if !ok || rel == "." {
			return fmt.Errorf("overlay %s: remove %s: unsafe path", name, p)
		}
		full := filepath.Join(root, filepath.FromSlash(rel))
		if _, err := os.Lstat(full); errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("overlay %s: remove %s: not found", name, p)
		} else if err != nil {
			return fmt.Errorf("overlay %s: remove %s: %w", name, p, err)
		}
		if err := os.RemoveAll(full); err != nil {
			return fmt.Errorf("overlay %s: remove %s: %w", name, p, err)
		}
	}
	return nil
}

// readEntry returns the contents of the regular file name in the tar.gz
// archive, and whether it is there.
func readEntry(archive []byte, name string) ([]byte, bool, error) {
	zr, err := gzip.NewReader(bytes.NewReader(archive))
	if err != nil {
		return nil, false, err
	}
	defer zr.Close()
	tr := tar.NewReader(zr)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			return nil, false, nil
		}
		if err != nil {
			return nil, false, err
		}
		if hdr.Typeflag != tar.TypeReg {
			continue
		}
		if rel, ok := safeRel(hdr.Name); ok && rel == name {
			b, err := io.ReadAll(tr)
			return b, err == nil, err
		}
	}
}
