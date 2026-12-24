package store

import (
	"bytes"
	"errors"
	"fmt"
	"io"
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
	if s.LogDamaged(); strings.Count(l.String(), m.ID+"/v2.unlisted: ") != 1 {
		t.Errorf("not said daily: %s", l)
	}
}

// Set aside, and the number not written (a crash there, a publish refused after it): it isn't used again all the same.
func TestSetAsideNumberStays(t *testing.T) {
	s := newTestStore(t)
	m := publish(t, s, "", map[string]string{"a.html": "one"})
	dir := filepath.Join(s.dir, m.ID)
	old := readFile(t, dir, "meta.json")
	publish(t, s, m.ID, map[string]string{"a.html": "two"})
	os.WriteFile(filepath.Join(dir, "meta.json"), []byte(old), 0o600)
	_, err := s.Publish(&Meta{ID: m.ID, Title: strings.Repeat("x", MetaMaxText+1)}, func(put func(string, io.Reader) error) error { return put("a.html", strings.NewReader("x")) })
	if err == nil {
		t.Fatal("published")
	}
	if got, _ := s.Get(m.ID); got.LastVersion != 2 {
		t.Errorf("last version %d", got.LastVersion)
	}
	os.WriteFile(filepath.Join(dir, "meta.json"), []byte(old), 0o600) // as before the number was written
	if got := publish(t, s, m.ID, map[string]string{"a.html": "three"}); got.Version != 3 {
		t.Errorf("v%d, after v2 was used", got.Version)
	}
}

// So it is when the older meta.json is put in the trash and the artifact back in the list, or the artifact is deleted with
// it; and when a damaged artifact is moved out of the data folder and a backup of it read in.
func TestOlderMetaInAndOutOfTheTrash(t *testing.T) {
	s := newTestStore(t)
	m := publish(t, s, "", map[string]string{"a.html": "one"})
	dir := filepath.Join(s.dir, m.ID)
	old := readFile(t, dir, "meta.json")
	var z bytes.Buffer
	s.Export(&z)
	publish(t, s, m.ID, map[string]string{"a.html": "two"})
	publish(t, s, m.ID, map[string]string{"a.html": "three"})
	os.WriteFile(filepath.Join(dir, "meta.json"), []byte(old), 0o600)
	if err := s.Delete(m.ID, 1); err != nil {
		t.Fatal(err)
	}
	if n, err := s.used(m.ID); n != 3 || err != nil {
		t.Errorf("deleted: used %d %v", n, err)
	}
	tr, _ := s.Trash()
	in := filepath.Join(s.dir, ".trash", tr[0].Key)
	os.Rename(filepath.Join(in, "v3.unlisted"), filepath.Join(in, "v3")) // as they were, the meta.json there damaged
	os.WriteFile(filepath.Join(in, "meta.json"), []byte(old), 0o600)
	if _, err := s.Restore(tr[0].Key); err != nil {
		t.Fatal(err)
	}
	s, _ = NewStore(s.dir)
	if readFile(t, dir, "v3.unlisted", "a.html") != "three" || readFile(t, dir, "v2.unlisted", "a.html") != "two" {
		t.Error("not kept")
	}

	o := publish(t, s, "", map[string]string{"a.html": "one"})
	z.Reset()
	s.Export(&z)
	publish(t, s, o.ID, map[string]string{"a.html": "two"})
	os.WriteFile(filepath.Join(s.dir, o.ID, "meta.json"), []byte("{"), 0o600)
	s.LogDamaged()
	os.Rename(filepath.Join(s.dir, o.ID), filepath.Join(t.TempDir(), "x"))
	if res, err := s.Import(bytes.NewReader(z.Bytes()), int64(z.Len()), true); err != nil || len(res.Added) != 1 {
		t.Fatalf("%+v %v", res, err)
	}
	if got := publish(t, s, o.ID, map[string]string{"a.html": "three"}); got.Version != 3 {
		t.Errorf("v%d, after v2 was used", got.Version)
	}
}

// A publish cut off whose folder couldn't be removed: gone with the next publish, which takes its number.
func TestCutOffPublishRemoved(t *testing.T) {
	s := newTestStore(t)
	m := publish(t, s, "", map[string]string{"a.html": "one"})
	os.Mkdir(filepath.Join(s.dir, m.ID, "v2"), 0o700)
	os.WriteFile(filepath.Join(s.dir, ".tmp", placing(m.ID, 2)), nil, 0o600)
	if got := publish(t, s, m.ID, map[string]string{"a.html": "two"}); got.Version != 2 {
		t.Errorf("v%d", got.Version)
	}
	if ents, _ := os.ReadDir(filepath.Join(s.dir, ".tmp")); len(ents) != 0 {
		t.Errorf("in .tmp: %v", ents)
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
		// Its links would show the versions published from here on, under the numbers of those moved away
		revoked := ""
		s.Deleted = func(id string, v int) error { revoked += fmt.Sprint(id, v, " "); return nil }
		if res := in(); len(res.Added) != 1 || revoked != fmt.Sprint(m.ID, 0, " ") {
			t.Errorf("%s: import, once moved: %+v, links revoked %q", name, res, revoked)
		}
		os.RemoveAll(filepath.Join(s.dir, m.ID))
		os.MkdirAll(filepath.Join(s.dir, m.ID, "v1"), 0o700) // no files: nothing to move
		if _, err := s.Restore(tr[0].Key); err != nil || revoked != strings.Repeat(fmt.Sprint(m.ID, 0, " "), 2) {
			t.Errorf("%s: restore, once moved: %v, links revoked %q", name, err, revoked)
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
	other := newTestStore(t)
	o := publish(t, other, "", map[string]string{"a.html": "one"})
	var z bytes.Buffer
	other.Export(&z)
	os.WriteFile(filepath.Join(s.dir, ".deleted", o.ID), []byte("x"), 0o600)
	os.Chmod(filepath.Join(s.dir, ".tmp"), 0o500) // copying anything out fails
	defer os.Chmod(filepath.Join(s.dir, ".tmp"), 0o700)
	if res, err := s.Import(bytes.NewReader(z.Bytes()), int64(z.Len()), true); err != nil || !strings.Contains(res.Failed[o.ID], ".deleted/"+o.ID) {
		t.Errorf("%+v %v", res, err)
	}
}
