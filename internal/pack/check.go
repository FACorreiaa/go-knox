package pack

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"fmt"
	"io"
	"sort"
)

// entryInfo is what Diff compares for one archive entry. Compressed bytes are
// deliberately ignored: they depend on the compress/flate version.
type entryInfo struct {
	typeflag byte
	mode     int64
	sum      [sha256.Size]byte
}

func manifest(archive []byte) (map[string]entryInfo, error) {
	zr, err := gzip.NewReader(bytes.NewReader(archive))
	if err != nil {
		return nil, err
	}
	defer zr.Close()
	tr := tar.NewReader(zr)
	m := map[string]entryInfo{}
	for {
		h, err := tr.Next()
		if err == io.EOF {
			return m, nil
		}
		if err != nil {
			return nil, err
		}
		e := entryInfo{typeflag: h.Typeflag, mode: h.Mode}
		if h.Typeflag == tar.TypeReg {
			s := sha256.New()
			if _, err := io.Copy(s, tr); err != nil {
				return nil, err
			}
			copy(e.sum[:], s.Sum(nil))
		}
		m[h.Name] = e
	}
}

// Diff compares the contents of two tar.gz archives: entry names, types,
// modes and the sha256 of each file. It returns one line per difference,
// sorted by path ("+ name" only in want, "- name" only in got, "~ name"
// changed), and nil when the contents match.
func Diff(got, want []byte) ([]string, error) {
	g, err := manifest(got)
	if err != nil {
		return nil, fmt.Errorf("read existing archive: %w", err)
	}
	w, err := manifest(want)
	if err != nil {
		return nil, fmt.Errorf("read fresh archive: %w", err)
	}
	names := map[string]bool{}
	for n := range g {
		names[n] = true
	}
	for n := range w {
		names[n] = true
	}
	sorted := make([]string, 0, len(names))
	for n := range names {
		sorted = append(sorted, n)
	}
	sort.Strings(sorted)
	var out []string
	for _, n := range sorted {
		ge, inG := g[n]
		we, inW := w[n]
		switch {
		case !inG:
			out = append(out, "+ "+n)
		case !inW:
			out = append(out, "- "+n)
		case ge != we:
			out = append(out, "~ "+n)
		}
	}
	return out, nil
}
