package store

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A deleted artifact is in no list, search or backup, and comes back as it was: its versions, comments, tags and
// place in the list. Put back, it is out of the trash.
func TestTrashPutsBack(t *testing.T) {
	s := newTestStore(t)
	m := publish(t, s, "", map[string]string{"index.html": "one"})
	publish(t, s, m.ID, map[string]string{"index.html": "two"})
	if _, err := s.AddComment(m.ID, "", 2, Spot{}, "直して", "phone"); err != nil {
		t.Fatal(err)
	}
	was, _ := s.Get(m.ID)
	if err := s.Delete(m.ID, 2); err != nil {
		t.Fatal(err)
	}
	if list, _ := s.List("", "", ""); len(list) != 0 {
		t.Errorf("listed: %v", list)
	}
	var zip bytes.Buffer
	if n, err := s.Export(&zip); n != 0 || err != nil {
		t.Errorf("in a backup: %d %v", n, err)
	}
	again, err := NewStore(s.dir) // a restart keeps it
	if err != nil {
		t.Fatal(err)
	}
	tr, err := again.Trash()
	if err != nil || len(tr) != 1 || tr[0].ID != m.ID || tr[0].Title != was.Title || tr[0].Version != 2 || tr[0].Size < 6 ||
		time.Since(tr[0].Deleted) > time.Minute || tr[0].Until.Sub(tr[0].Deleted) != TrashKeep {
		t.Fatalf("trash: %+v %v", tr, err)
	}
	if _, err := again.Restore(tr[0].Key); err != nil {
		t.Fatal(err)
	}
	now, err := s.Get(m.ID)
	if err != nil || len(now.Versions) != 2 || len(now.Comments) != 1 || !now.Updated.Equal(was.Updated) || now.Title != was.Title {
		t.Errorf("back: %+v %v", now, err)
	}
	if f, err := s.Open(m.ID, 1, "index.html"); err != nil {
		t.Errorf("its files: %v", err)
	} else {
		f.Close()
	}
	if tr, _ := s.Trash(); len(tr) != 0 {
		t.Errorf("still in the trash: %v", tr)
	}
	if _, err := s.Restore(tr[0].Key); !errors.Is(err, ErrNotFound) {
		t.Errorf("twice: %v", err)
	}
}

// One read in from a backup meanwhile isn't written over; that one deleted too, both are in the trash, and the
// one put back doesn't use again a number the other had used.
func TestTrashHoldsTwoOfOne(t *testing.T) {
	s := newTestStore(t)
	m := publish(t, s, "", map[string]string{"index.html": "one"})
	var zip bytes.Buffer
	s.Export(&zip)
	if err := s.Delete(m.ID, 1); err != nil {
		t.Fatal(err)
	}
	first, _ := s.Trash()
	if res, err := s.Import(bytes.NewReader(zip.Bytes()), int64(zip.Len()), true); err != nil || len(res.Added) != 1 {
		t.Fatalf("%+v %v", res, err)
	}
	if _, err := s.Restore(first[0].Key); !errors.Is(err, ErrBack) {
		t.Errorf("over the one here: %v", err)
	}
	v2 := publish(t, s, m.ID, map[string]string{"index.html": "two"})
	if err := s.Delete(m.ID, v2.Version); err != nil {
		t.Fatal(err)
	}
	if tr, _ := s.Trash(); len(tr) != 2 {
		t.Fatalf("trash: %+v", tr)
	}
	if _, err := s.Restore(first[0].Key); err != nil {
		t.Fatal(err)
	}
	if got := publish(t, s, m.ID, map[string]string{"index.html": "three"}); got.Version <= v2.Version {
		t.Errorf("v%d again (v%d was used)", got.Version, v2.Version)
	}
}

// After TrashKeep it is removed for good, not a moment before; by hand, at once. Its numbers stay used.
func TestTrashPurges(t *testing.T) {
	s := newTestStore(t)
	captureLog(t)
	for _, by := range []func(Trashed) error{
		func(tr Trashed) error { s.PurgeOld(tr.Until); return nil },
		func(tr Trashed) error { return s.Purge(tr.Key) },
	} {
		m := publish(t, s, "", map[string]string{"index.html": "one"})
		if err := s.Delete(m.ID, 1); err != nil {
			t.Fatal(err)
		}
		tr, _ := s.Trash()
		s.PurgeOld(tr[0].Until.Add(-time.Second))
		if tr, _ := s.Trash(); len(tr) != 1 {
			t.Fatal("removed early")
		}
		if err := by(tr[0]); err != nil {
			t.Fatal(err)
		}
		if tr, _ := s.Trash(); len(tr) != 0 {
			t.Errorf("not removed: %v", tr)
		}
		if ents, _ := os.ReadDir(filepath.Join(s.dir, ".tmp")); len(ents) != 0 {
			t.Errorf("left: %v", ents)
		}
		if n, _ := s.used(m.ID); n != 1 {
			t.Errorf("used: %d", n)
		}
	}
	for _, key := range []string{"", "..", "../x", "0123456789ab", "0123456789ab-1/..", "0123456789ab-1"} { // no such, or no key
		if err := s.Purge(key); !errors.Is(err, ErrNotFound) {
			t.Errorf("purge %q: %v", key, err)
		}
		if _, err := s.Restore(key); !errors.Is(err, ErrNotFound) {
			t.Errorf("restore %q: %v", key, err)
		}
	}
}

// One whose meta can't be read is in the trash by its id, and isn't put back: the list couldn't show it.
// One in the data folder is said in the log, as the list leaves it out.
func TestDamagedMetaIsSaid(t *testing.T) {
	s := newTestStore(t)
	m, o := publish(t, s, "", map[string]string{"a.html": "x"}), publish(t, s, "", map[string]string{"a.html": "y"})
	s.Delete(m.ID, 1)
	tr, _ := s.Trash()
	os.WriteFile(filepath.Join(s.dir, ".trash", tr[0].Key, "meta.json"), []byte("{"), 0o600)
	os.WriteFile(filepath.Join(s.dir, o.ID, "meta.json"), nil, 0o600) // as a power loss may leave it
	l := captureLog(t)
	if tr, _ := s.Trash(); len(tr) != 1 || tr[0].Title != m.ID {
		t.Errorf("trash: %+v", tr)
	}
	if _, err := s.Restore(tr[0].Key); !errors.Is(err, ErrTrashMeta) {
		t.Errorf("restored: %v", err)
	}
	s.LogDamaged()
	if !strings.Contains(l.String(), o.ID+": its meta.json can't be read") {
		t.Errorf("log: %s", l)
	}
}

// A disk with no room refuses even the rename aside: it is removed where it is, as the trash is what frees the
// room. What a crash left of a delete (an empty folder) isn't shown.
func TestPurgeWithoutRoom(t *testing.T) {
	s := newTestStore(t)
	m := publish(t, s, "", map[string]string{"index.html": "one", "sub/a.txt": "x"})
	s.Delete(m.ID, 1)
	os.Mkdir(filepath.Join(s.dir, ".trash", "0123456789ab-5"), 0o700)
	tr, _ := s.Trash()
	if len(tr) != 1 {
		t.Fatalf("trash: %+v", tr)
	}
	tmp := filepath.Join(s.dir, ".tmp")
	os.Chmod(tmp, 0o500)
	defer os.Chmod(tmp, 0o700)
	if err := s.Purge(tr[0].Key); err != nil {
		t.Fatal(err)
	}
	if ents, _ := os.ReadDir(filepath.Join(s.dir, ".trash")); len(ents) != 0 {
		t.Errorf("left: %v", ents)
	}
}

// Put back, published to and deleted again while a backup of it is read in: the number used meanwhile isn't
// used again.
func TestImportDuringRestore(t *testing.T) {
	s := newTestStore(t)
	m := publish(t, s, "", map[string]string{"index.html": "one"})
	var zip bytes.Buffer
	s.Export(&zip)
	s.Delete(m.ID, 1)
	defer func(f func(string) error) { syncDir = f }(syncDir)
	was, once := syncDir, false
	syncDir = func(d string) error {
		if !once { // the import's files, before it takes the lock
			once = true
			tr, _ := s.Trash()
			if _, err := s.Restore(tr[0].Key); err != nil {
				t.Error(err)
			}
			publish(t, s, m.ID, map[string]string{"index.html": "two"})
			if err := s.Delete(m.ID, 2); err != nil {
				t.Error(err)
			}
		}
		return was(d)
	}
	if res, err := s.Import(bytes.NewReader(zip.Bytes()), int64(zip.Len()), true); err != nil || len(res.Added) != 1 || !once {
		t.Fatalf("%+v %v", res, err)
	}
	if got := publish(t, s, m.ID, map[string]string{"index.html": "other"}); got.Version != 3 {
		t.Errorf("v%d, after v2 was used", got.Version)
	}
}
