package store

import (
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A path cleanPath accepts stays inside the folder it is joined to, and names no dot file.
func FuzzCleanPath(f *testing.F) {
	for _, s := range []string{"index.html", "a/b.png", "../x", "/etc/passwd", `a\..\..\x`, "./.git/config", "a//b", "C:x", "..."} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, p string) {
		c, err := cleanPath(p)
		if err != nil {
			return
		}
		if !filepath.IsLocal(filepath.FromSlash(c)) || strings.HasPrefix(c, ".") || strings.Contains(c, "/.") {
			t.Errorf("%q accepted as %q", p, c)
		}
	})
}

// Any zip, imported, writes nothing outside the data folder, and doesn't panic.
func FuzzImport(f *testing.F) {
	s := newTestStore(f)
	publish(f, s, "", map[string]string{"index.html": "<h1>x</h1>", "a/b.txt": "b"})
	var buf bytes.Buffer
	if _, err := s.Export(&buf); err != nil {
		f.Fatal(err)
	}
	f.Add(buf.Bytes())
	f.Add([]byte("PK\x05\x06" + strings.Repeat("\x00", 18)))
	f.Fuzz(func(t *testing.T, z []byte) {
		root := t.TempDir()
		dir := filepath.Join(root, "data")
		s, err := NewStore(dir)
		if err != nil {
			t.Fatal(err)
		}
		s.Import(bytes.NewReader(z), int64(len(z)), true)
		filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if p != root && p != dir && !strings.HasPrefix(p, dir+string(os.PathSeparator)) {
				t.Errorf("written outside the data folder: %s", p)
			}
			return nil
		})
	})
}
