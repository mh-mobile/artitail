package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// TrashKeep is how long a deleted artifact can be put back.
const TrashKeep = 30 * 24 * time.Hour

// ErrBack: an artifact in the trash is in the list too (a backup of it read in since).
var ErrBack = Words{"同じ成果物がもう一覧にあります。先にそちらを削除してください", "The same artifact is in the list already: delete that one first"}

// ErrTrashMeta: what it was can't be read, so the list couldn't show it.
var ErrTrashMeta = Words{"meta.json を読めないので、戻せません", "Its meta.json can't be read, so it can't be put back"}

// A deleted artifact is its folder, whole, at <data>/.trash/<id>-<when, in Unix seconds>: the time is in the name
// as a copied folder (to another Mac) loses its dates, and one id can be there twice (deleted, read in from a
// backup, deleted again).
var reTrash = regexp.MustCompile(`^([0-9a-f]{12})-([0-9]{1,11})$`)

func trashKey(key string) (id string, at time.Time, ok bool) {
	m := reTrash.FindStringSubmatch(key)
	if m == nil {
		return "", time.Time{}, false
	}
	n, _ := strconv.ParseInt(m[2], 10, 64)
	return m[1], time.Unix(n, 0), true
}

// Trashed is a deleted artifact as the settings show it.
type Trashed struct {
	Key     string    `json:"key"`
	ID      string    `json:"id"`
	Title   string    `json:"title"` // its id if its meta can't be read
	Version int       `json:"version,omitempty"`
	Deleted time.Time `json:"deleted"`
	Until   time.Time `json:"until"` // removed for good then
	Size    int64     `json:"size"`  // what removing it frees
}

// Trash lists the deleted artifacts, the last deleted first.
func (s *Store) Trash() ([]Trashed, error) {
	ents, err := os.ReadDir(filepath.Join(s.dir, ".trash"))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	out := []Trashed{}
	for _, e := range ents {
		id, at, ok := trashKey(e.Name())
		if !ok {
			continue
		}
		dir := filepath.Join(s.dir, ".trash", e.Name())
		if os.Remove(dir) == nil { // an empty one, which a crash in toTrash left (one it makes now does without)
			continue
		}
		t := Trashed{Key: e.Name(), ID: id, Title: id, Deleted: at, Until: at.Add(TrashKeep), Size: sizeOf(dir, map[[2]uint64]bool{}, "")}
		if m, err := readMeta(dir); err == nil {
			t.Title, t.Version = m.Title, m.Version
		}
		out = append(out, t)
	}
	slices.SortFunc(out, func(a, b Trashed) int { return b.Deleted.Compare(a.Deleted) })
	return out, nil
}

// toTrash moves artifact id's folder there: the delete itself, in one step; under s.mu. Its links go just before
// it, and once the place is made (a folder that can't be written), so nothing likely to fail comes after them.
func (s *Store) toTrash(id string) error {
	at, to := time.Now().Unix(), ""
	for ; ; at++ { // deleted twice in a second
		to = filepath.Join(s.dir, ".trash", fmt.Sprintf("%s-%d", id, at))
		if err := os.Mkdir(to, 0o700); err == nil {
			break
		} else if !errors.Is(err, fs.ErrExist) {
			return err
		}
	}
	err := s.forget(id, 0)
	os.Remove(to)
	if err != nil {
		return err
	}
	if err := os.Rename(filepath.Join(s.dir, id), to); err != nil {
		return err
	}
	// The move, for a power loss: else the artifact could come back without its links, which are gone for good
	for _, d := range []string{filepath.Join(s.dir, ".trash"), s.dir} {
		if err := syncDir(d); err != nil { // it's out of the list, so not an error
			log.Printf("delete %s: sync: %v", id, err)
		}
	}
	return nil
}

// Restore puts a deleted artifact back in the list as it was, with its versions and comments. Its share links
// stay revoked.
func (s *Store) Restore(key string) (*Meta, error) {
	id, _, ok := trashKey(key)
	if !ok {
		return nil, ErrNotFound
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	from, dir := filepath.Join(s.dir, ".trash", key), filepath.Join(s.dir, id)
	m, err := readMeta(from)
	if _, serr := os.Lstat(from); errors.Is(serr, fs.ErrNotExist) {
		return nil, ErrNotFound // removed, or put back, meanwhile
	} else if err != nil || m.ID != id {
		log.Printf("restore %s: %v", key, err)
		return nil, ErrTrashMeta
	}
	if err := s.asideNewer(from, m); err != nil { // an older meta.json put there by hand, as this one couldn't be read
		return nil, err
	}
	if _, err := s.get(id); err == nil {
		return nil, ErrBack
	} else if err := s.inTheWay(id); err != nil {
		return nil, err
	}
	// Numbers used since under its id (a backup of it read in, published to and deleted) stay used
	used, err := s.used(id)
	if err != nil {
		return nil, err
	}
	// Its keys an agent's retry took to another artifact while it was here stay that one's: a key answers one
	// artifact, after a restart too (the folders are read in any order)
	n := len(m.requests)
	m.requests = slices.DeleteFunc(m.requests, func(r request) bool {
		d, ok := s.reqs[r.Key]
		if !ok || d.id == id {
			return false
		}
		h, err := s.get(d.id)
		if err != nil {
			return false
		}
		_, listed := h.At(d.V)
		return listed
	})
	write := len(m.requests) != n
	if used > max(m.Version, m.LastVersion) {
		m.LastVersion, write = used, true
	}
	if write {
		if err := writeMetaSynced(filepath.Join(from, "meta.json"), m); err != nil && !errors.Is(err, ErrUnsynced) {
			return nil, err
		}
	}
	if err := s.forget(id, 0); err != nil { // of a folder of it moved out by hand: they'd show versions published from here on
		return nil, err
	}
	if err := os.RemoveAll(dir); err != nil { // empty folders a crash left, only (inTheWay)
		return nil, err
	}
	if err := os.Rename(from, dir); err != nil {
		return nil, err
	}
	s.remember(m)
	for _, d := range []string{s.dir, filepath.Join(s.dir, ".trash")} {
		if err := syncDir(d); err != nil {
			log.Printf("restore %s: sync: %v", id, err)
		}
	}
	return m, nil
}

// used is the highest version number a deleted artifact id had used here; 0 if none was deleted.
func (s *Store) used(id string) (n int, err error) {
	b, err := os.ReadFile(filepath.Join(s.dir, ".deleted", id))
	if errors.Is(err, fs.ErrNotExist) {
		return 0, nil
	} else if err != nil {
		return 0, err
	}
	if err := json.Unmarshal(b, &n); err != nil { // not taken for none: a number used again shows the deleted version, from caches
		return 0, Words{fmt.Sprintf("データフォルダの .deleted/%s（使った版の番号）が壊れています。データフォルダの外へ動かしてから、もう一度試してください", id),
			fmt.Sprintf(".deleted/%s in the data folder (the version numbers used) is damaged: move it out of the data folder, then try again", id)}
	}
	return n, nil
}

// ErrInTheWay: the folder of an artifact here holds files, but can't be listed: no meta.json, a damaged one, or
// another's. It may hold versions newer than what is to be put in its place, so it is left for a person.
type ErrInTheWay string

func (e ErrInTheWay) Error() string {
	return "its folder here can't be read as an artifact (meta.json missing, damaged or another's): move the folder " + string(e) + " out of the data folder, then try again"
}

func (e ErrInTheWay) JaText() string {
	return "データフォルダに、この成果物の読めないフォルダがあります（meta.json がない、壊れている、または別の成果物のもの）。フォルダ " + string(e) + " をデータフォルダの外へ動かしてから、もう一度試してください"
}

// inTheWay is ErrInTheWay for such a folder of id; nil for one listed, none, or one without files (a crash's).
func (s *Store) inTheWay(id string) error {
	if _, err := s.get(id); err == nil {
		return nil
	}
	files := false
	filepath.WalkDir(filepath.Join(s.dir, id), func(_ string, d fs.DirEntry, err error) error {
		files = files || err != nil && !errors.Is(err, fs.ErrNotExist) || err == nil && !d.IsDir()
		return nil
	})
	if files {
		s.keepNumbers(id)
		return ErrInTheWay(id)
	}
	return nil
}

// keepNumbers takes the numbers of the version folders of id, which can't be read, for used: moved out of the data folder,
// and a backup of it read in, a new version under one of them would show the old one, from caches.
func (s *Store) keepNumbers(id string) {
	used, err := s.used(id)
	top := used
	ents, _ := os.ReadDir(filepath.Join(s.dir, id))
	for _, e := range ents {
		n, _ := versionOf(strings.TrimSuffix(e.Name(), asideExt))
		top = max(top, n)
	}
	if err != nil || top == used {
		return
	}
	if err = os.MkdirAll(filepath.Join(s.dir, ".deleted"), 0o700); err == nil {
		err = writeJSONAtomic(filepath.Join(s.dir, ".deleted", id), top)
	}
	if err != nil {
		log.Printf("%s: its version numbers not kept: %v", id, err)
	}
}

// Purge removes a deleted artifact for good.
func (s *Store) Purge(key string) error {
	if _, _, ok := trashKey(key); !ok {
		return ErrNotFound
	}
	// Moved aside in one step, then removed: a removal that fails halfway can't leave one that could be put back
	// without some of its files. What's left in .tmp goes on the next start.
	dir, tmp := filepath.Join(s.dir, ".trash", key), filepath.Join(s.dir, ".tmp", "del-"+key)
	os.RemoveAll(tmp) // left of one the same
	s.mu.Lock()       // Restore may be at it; not while the files go, which takes seconds for many
	err := os.Rename(dir, tmp)
	if errors.Is(err, fs.ErrNotExist) {
		s.mu.Unlock()
		return ErrNotFound
	}
	if err != nil { // a full disk refuses even a rename (APFS), and this is what frees it: without its meta it can't be put back
		tmp = dir
		err = os.Remove(filepath.Join(dir, "meta.json"))
	}
	s.mu.Unlock()
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if err := os.RemoveAll(tmp); err != nil {
		log.Printf("purge %s: %q", key, err)
		if tmp == dir { // still in the trash, by its id
			return err
		}
	}
	return nil
}

// PurgeOld removes for good what was deleted TrashKeep before now.
func (s *Store) PurgeOld(now time.Time) {
	ents, _ := os.ReadDir(filepath.Join(s.dir, ".trash"))
	for _, e := range ents {
		if _, at, ok := trashKey(e.Name()); ok && now.Sub(at) >= TrashKeep {
			if err := s.Purge(e.Name()); err != nil {
				log.Printf("trash: %s: not removed (tried again tomorrow): %v", e.Name(), err)
			} else {
				log.Printf("trash: %s, deleted %d days ago: removed for good", e.Name(), int(TrashKeep.Hours()/24))
			}
		}
	}
}

// LogDamaged says in the log which artifacts' meta.json can't be read, or is another's (get says so): their files
// are there, but the list can't show them.
func (s *Store) LogDamaged() {
	ents, _ := os.ReadDir(s.dir)
	for _, e := range ents {
		if !validID(e.Name()) || !e.IsDir() {
			continue
		}
		if _, err := s.get(e.Name()); err != nil && !errors.Is(err, ErrNotFound) {
			log.Printf("%s: its meta.json can't be read, so it isn't listed (its files are still there): %v", e.Name(), err)
		}
		s.mu.Lock()
		s.inTheWay(e.Name()) // its numbers kept, before it is moved out
		s.mu.Unlock()
		files, _ := os.ReadDir(filepath.Join(s.dir, e.Name()))
		for _, f := range files {
			if strings.Contains(f.Name(), asideExt) {
				log.Printf("%s/%s: a version its meta.json doesn't know, set aside: not listed, nor in a backup. Publish its files again, or remove that folder", e.Name(), f.Name())
			}
		}
	}
}
