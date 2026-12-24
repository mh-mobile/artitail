package store

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func readFile(t *testing.T, p ...string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(p...))
	if err != nil {
		t.Error(err)
	}
	return string(b)
}

// An older meta.json put back by hand (from Time Machine): the versions it doesn't know are kept, set aside, at this
// start and the later ones, and their numbers aren't used again. So they are when it is put back while the service
// runs, and an artifact is published to; and put back twice.
func TestOlderMetaPutBack(t *testing.T) {
	s := newTestStore(t)
	m := publish(t, s, "", map[string]string{"a.html": "one"})
	dir := filepath.Join(s.dir, m.ID)
	old := readFile(t, dir, "meta.json")
	put := func() { os.WriteFile(filepath.Join(dir, "meta.json"), []byte(old), 0o600) }
	start := func() {
		t.Helper()
		var err error
		if s, err = NewStore(s.dir); err != nil {
			t.Fatal(err)
		}
	}
	publish(t, s, m.ID, map[string]string{"a.html": "two"})
	pic := filepath.Join(dir, commentDir, "0123abcd-1.jpg") // of a comment the older meta.json doesn't have
	os.MkdirAll(filepath.Dir(pic), 0o700)
	os.WriteFile(pic, []byte("pic"), 0o600)
	put()
	l := captureLog(t)
	start()
	if !strings.Contains(l.String(), "v2.unlisted") {
		t.Errorf("log: %s", l)
	}
	if got := publish(t, s, m.ID, map[string]string{"a.html": "three"}); got.Version != 3 {
		t.Errorf("v%d, after v2 was used", got.Version)
	}
	start()
	if readFile(t, dir, "v2.unlisted", "a.html") != "two" || readFile(t, pic) != "pic" {
		t.Error("v2 or the picture isn't as it was")
	}
	put()
	if got := publish(t, s, m.ID, map[string]string{"a.html": "four"}); got.Version != 4 { // no start between
		t.Errorf("v%d, after v3 was used", got.Version)
	}
	os.Mkdir(filepath.Join(dir, "v5"), 0o700)
	os.Mkdir(filepath.Join(dir, "v5.unlisted"), 0o700)
	start()
	start()
	if readFile(t, dir, "v3.unlisted", "a.html") != "three" || readFile(t, dir, "v2.unlisted", "a.html") != "two" || readFile(t, dir, "v4", "a.html") != "four" {
		t.Error("a version isn't as it was")
	}
	if _, err := os.Stat(filepath.Join(dir, "v5.unlisted-2")); err != nil {
		t.Error(err)
	}
	if got, err := s.Get(m.ID); err != nil || got.Version != 4 || got.LastVersion != 5 || len(got.Versions) != 2 {
		t.Errorf("%+v %v", got, err)
	}
}

// A folder copied by hand under another id: one row, and a backup that says it left the copy out.
func TestCopiedFolderNotListed(t *testing.T) {
	s := newTestStore(t)
	m := publish(t, s, "", map[string]string{"a.html": "one"})
	if err := os.CopyFS(filepath.Join(s.dir, "aaaaaaaaaaaa"), os.DirFS(filepath.Join(s.dir, m.ID))); err != nil {
		t.Fatal(err)
	}
	publish(t, s, m.ID, map[string]string{"a.html": "two"})
	if l, err := s.List("", "", ""); err != nil || len(l) != 1 || l[0].Version != 2 {
		t.Errorf("%+v %v", l, err)
	}
	var z bytes.Buffer
	var left ErrLeftOut
	if n, err := s.Export(&z); n != 1 || !errors.As(err, &left) || len(left) != 1 || left[0] != "aaaaaaaaaaaa" {
		t.Errorf("%d %v", n, err)
	}
}

// An artifact whose meta.json is damaged, missing or another's: a backup read in and a restore say which folder to move,
// before anything is copied out, and then go through.
func TestDamagedInTheWay(t *testing.T) {
	for name, damage := range map[string]func(meta string){
		"damaged":   func(p string) { os.WriteFile(p, []byte("{"), 0o600) },
		"missing":   func(p string) { os.Remove(p) },
		"another's": func(p string) { os.WriteFile(p, []byte(`{"id":"bbbbbbbbbbbb"}`), 0o600) },
	} {
		s := newTestStore(t)
		m := publish(t, s, "", map[string]string{"a.html": "one"})
		var z bytes.Buffer
		s.Export(&z)
		in := func() *ImportResult {
			res, err := s.Import(bytes.NewReader(z.Bytes()), int64(z.Len()), true)
			if err != nil {
				t.Fatal(err)
			}
			return res
		}
		s.Delete(m.ID, 1)
		if res := in(); len(res.Added) != 1 {
			t.Fatalf("%+v", res)
		}
		damage(filepath.Join(s.dir, m.ID, "meta.json"))
		os.Chmod(filepath.Join(s.dir, ".tmp"), 0o500) // copying anything out fails
		if res := in(); !strings.Contains(res.Failed[m.ID], "move the folder "+m.ID) {
			t.Errorf("%s: import: %+v", name, res)
		}
		os.Chmod(filepath.Join(s.dir, ".tmp"), 0o700)
		tr, _ := s.Trash()
		if _, err := s.Restore(tr[0].Key); !errors.Is(err, ErrInTheWay(m.ID)) {
			t.Errorf("%s: restore: %v", name, err)
		}
		if err := os.Rename(filepath.Join(s.dir, m.ID), filepath.Join(t.TempDir(), "x")); err != nil {
			t.Fatal(err)
		}
		if _, err := s.Restore(tr[0].Key); err != nil {
			t.Errorf("%s: restore, once moved: %v", name, err)
		}
	}
}

// A version's delete that can't be written leaves its links; one whose links can't go leaves the version.
func TestDeleteVersionAllOrNothing(t *testing.T) {
	s := newTestStore(t)
	m := publish(t, s, "", map[string]string{"a.html": "one"})
	publish(t, s, m.ID, map[string]string{"a.html": "two"})
	dir, revoked, no := filepath.Join(s.dir, m.ID), 0, error(nil)
	s.Deleted = func(string, int) error { revoked++; return no }
	os.Chmod(dir, 0o500)
	_, err := s.DeleteVersion(m.ID, 2)
	os.Chmod(dir, 0o700)
	if err == nil || revoked != 0 {
		t.Errorf("not written: %v, links revoked %d", err, revoked)
	}
	no = errors.New("x")
	if _, err := s.DeleteVersion(m.ID, 2); err == nil {
		t.Error("deleted, its links left")
	}
	if got, _ := s.Get(m.ID); got.Version != 2 {
		t.Errorf("v%d", got.Version)
	}
	if _, err := os.Stat(filepath.Join(dir, "meta.json.tmp")); err == nil {
		t.Error("meta.json.tmp left")
	}
}

// A name JSON can't hold as it is: refused, on any disk.
func TestNameNotUTF8(t *testing.T) {
	if _, err := cleanPath("caf\xe9.txt"); err == nil || !strings.Contains(err.Error(), `caf\xe9.txt`) || !strings.Contains(err.Error(), "UTF-8") {
		t.Errorf("%v", err)
	}
}

// Damaged settings and version numbers aren't taken for none: nothing is written over them, or numbered again.
func TestDamagedAsideFiles(t *testing.T) {
	f := &SettingsFile{Path: filepath.Join(t.TempDir(), "s.json")}
	os.WriteFile(f.Path, []byte(`{"share":true,`), 0o600)
	l := captureLog(t)
	if f.Load(); f.Load().Share || strings.Count(l.String(), "settings:") != 1 {
		t.Errorf("log: %s", l)
	}
	if err := f.Update(func(s *Settings) { s.Ask = true }); !errors.Is(err, ErrSettings) || readFile(t, f.Path) != `{"share":true,` {
		t.Errorf("%v", err)
	}
	s := newTestStore(t)
	m := publish(t, s, "", map[string]string{"a.html": "one"})
	s.Delete(m.ID, 1)
	os.WriteFile(filepath.Join(s.dir, ".deleted", m.ID), []byte("x"), 0o600)
	tr, _ := s.Trash()
	if _, err := s.Restore(tr[0].Key); err == nil || !strings.Contains(err.Error(), ".deleted/"+m.ID) {
		t.Errorf("%v", err)
	}
}
