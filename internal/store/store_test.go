package store

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

func TestLegacyMetaBackfill(t *testing.T) {
	s := newTestStore(t)
	id := "0123456789ab"
	os.MkdirAll(filepath.Join(s.dir, id), 0o755)
	os.WriteFile(filepath.Join(s.dir, id, "meta.json"), []byte(`{"id":"`+id+`","title":"old","entry":"index.html","version":1,"files":["index.html"]}`), 0o644)
	m, err := s.Get(id)
	if err != nil {
		t.Fatal(err)
	}
	if v, ok := m.At(0); !ok || v.Entry != "index.html" || len(m.Versions) != 1 {
		t.Fatalf("backfill: %+v", m.Versions)
	}
}

func TestPickEntry(t *testing.T) {
	for want, files := range map[string][]string{
		"index.html":  {"a.html", "index.html"},
		"clip.mp4":    {"a/poster.jpg", "clip.mp4", "notes.txt"},
		"deck.pdf":    {"deck.pdf", "src/deck.key"},
		"docs/r.html": {"assets/a.png", "docs/r.html"},
		"README.md":   {"shot.png", "README.md"},
		"demo.mp4":    {"README.md", "demo.mp4"},
		"news.mp3":    {"cover.jpg", "news.mp3", "script.md"}, // with its script, which Ask AI reads
		// Several photos: the first the viewer shows, numbers by value; and the image kinds of phones
		"image-2.png":  {"image-10.png", "image-2.png"},
		"image.jpg":    {"image-2.jpg", "image.jpg"},
		"p/img9.jpg":   {"p/img10.jpg", "p/img9.jpg", "z.txt"},
		"photo.heic":   {"a.txt", "photo.heic"},
		"photo.heif":   {"a.bin", "photo.heif"},
		"picture.avif": {"a.dat", "picture.avif"},
	} {
		if got := pickEntry("", files); got != want {
			t.Errorf("pickEntry(%v) = %q, want %q", files, got, want)
		}
	}
}

// .tmp leftovers from a crash are cleared at startup.
func TestTmpCleanedOnStart(t *testing.T) {
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, ".tmp", "up-123"), 0o755)
	if _, err := NewStore(dir); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, ".tmp", "up-123")); err == nil {
		t.Error("stale upload dir survived restart")
	}
}

// Two first publishes of one project, spelled differently and at the same time, store one spelling.
func TestProjectSpelledOnceWhenPublishedTogether(t *testing.T) {
	s := newTestStore(t)
	var synced atomic.Int32
	defer func(f func(*os.File) error) { fsync = f }(fsync)
	fsync = func(*os.File) error { synced.Add(1); return nil }
	s.mu.Lock() // both get as far as the lock
	var wg sync.WaitGroup
	for _, p := range []string{"ArtiTail", "artitail"} {
		wg.Go(func() {
			if _, err := s.Publish(&Meta{Title: p, Project: p}, func(put func(string, io.Reader) error) error {
				return put("a.html", strings.NewReader("x"))
			}); err != nil {
				t.Error(err)
			}
		})
	}
	for start := time.Now(); synced.Load() < 4 && time.Since(start) < 5*time.Second; { // their files, each and its folder
		time.Sleep(10 * time.Millisecond)
	}
	time.Sleep(200 * time.Millisecond)
	s.mu.Unlock()
	wg.Wait()
	l, _ := s.List("", "", "")
	if len(l) != 2 || l[0].Project != l[1].Project {
		for _, m := range l {
			t.Errorf("published in %q", m.Project)
		}
	}
}

// A new artifact's folder appears whole, with its meta: a crash mid-publish can't leave one without it (neither
// listed nor backed up). Watched while artifacts are published.
func TestNewArtifactAppearsWhole(t *testing.T) {
	s := newTestStore(t)
	done, seen := make(chan struct{}), make(chan string, 1)
	go func() {
		defer close(seen)
		for {
			select {
			case <-done:
				return
			default:
			}
			ents, _ := os.ReadDir(s.dir)
			for _, e := range ents {
				dir := filepath.Join(s.dir, e.Name())
				if _, err := os.Stat(filepath.Join(dir, "meta.json")); validID(e.Name()) && errors.Is(err, fs.ErrNotExist) {
					if _, err := os.Stat(dir); err == nil {
						seen <- e.Name()
						return
					}
				}
			}
		}
	}()
	for range 10 {
		publish(t, s, "", map[string]string{"a.html": "x"})
	}
	close(done)
	if id, ok := <-seen; ok {
		t.Errorf("%s was there without its meta", id)
	}
}

// failSync makes syncDir fail for the folders fails picks, until stop or the end of the test.
func failSync(t *testing.T, fails func(dir string) bool) (stop func()) {
	sync := syncDir
	stop = func() { syncDir = sync }
	t.Cleanup(stop)
	syncDir = func(d string) error {
		if fails(d) {
			return errors.New("sync failed")
		}
		return sync(d)
	}
	return stop
}

// A new artifact whose folder couldn't be synced isn't put in place: it could come back without its meta.
func TestNewArtifactNotPlacedUnsynced(t *testing.T) {
	s := newTestStore(t)
	failSync(t, func(d string) bool { return strings.HasPrefix(filepath.Base(d), "new-") })
	if m, err := s.Publish(&Meta{CreatedBy: "local"}, func(put func(string, io.Reader) error) error {
		return put("a.html", strings.NewReader("x"))
	}); err == nil {
		t.Errorf("published: %s", m.ID)
	}
	if ents, _ := os.ReadDir(s.dir); len(ents) != 1 { // .tmp
		t.Errorf("in the data folder: %v", ents)
	}
}

// A deleted version's files stay while the meta that unlists it may not survive a power loss (its folder's sync
// failed): the version would come back without them. The next start removes them.
func TestDeleteVersionKeepsFilesUntilSynced(t *testing.T) {
	s := newTestStore(t)
	m := publish(t, s, "", map[string]string{"a.html": "1"})
	publish(t, s, m.ID, map[string]string{"a.html": "2"})
	dir := filepath.Join(s.dir, m.ID)
	stop := failSync(t, func(d string) bool { return d == dir })
	if got, err := s.DeleteVersion(m.ID, 2); err != nil || got.Version != 1 {
		t.Fatalf("%v %+v", err, got)
	}
	if _, err := os.Stat(filepath.Join(dir, "v2", "a.html")); err != nil {
		t.Errorf("removed before its delete was synced: %v", err)
	}
	stop()
	if _, err := NewStore(s.dir); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "v2")); err == nil {
		t.Error("still there after a start")
	}
}

// Every file and folder of a version is on the disk before the meta that lists it, so a power loss can't
// leave a listed version with missing or empty files. Publishing and importing.
func TestSyncedBeforeListed(t *testing.T) {
	s := newTestStore(t)
	m := publish(t, s, "", map[string]string{"a.html": "1"})
	var synced []string
	listed := func() bool { return false }
	defer func(f func(*os.File) error) { fsync = f }(fsync)
	fsync = func(f *os.File) error {
		if !listed() {
			synced = append(synced, filepath.ToSlash(f.Name()))
		}
		return nil
	}
	check := func(what string, want ...string) {
		t.Helper()
		for _, w := range want {
			if !slices.ContainsFunc(synced, func(p string) bool { return strings.HasSuffix(p, "/"+w) }) {
				t.Errorf("%s: %s not synced before it was listed (synced %q)", what, w, synced)
			}
		}
	}
	listed = func() bool { cur, _ := s.Get(m.ID); return cur.Version == 2 }
	publish(t, s, m.ID, map[string]string{"a.html": "2", "sub/b.txt": "3"})
	check("publish", "a.html", "sub", "sub/b.txt")

	synced = nil
	listed = func() bool { _, err := s.Get(badID); return err == nil }
	z := buildZip(map[string]string{badID + "/meta.json": backupMeta(badID, nil, "sub/b.txt"), badID + "/v1/sub/b.txt": "x"})
	if res, err := s.Import(bytes.NewReader(z), int64(len(z)), true); err != nil || len(res.Added) != 1 {
		t.Fatalf("import: %v %+v", err, res)
	}
	check("import", "v1", "v1/sub", "v1/sub/b.txt", "meta.json")
}

func storePub(t *testing.T, s *Store, id, body string) (*Meta, error) {
	t.Helper()
	return s.Publish(&Meta{ID: id, Title: "t"}, func(put func(string, io.Reader) error) error {
		return put("index.html", strings.NewReader(body))
	})
}

// A folder copied by hand in the data folder keeps the original's meta: a version sent to the copy's id is
// refused, never written over the original's latest.
func TestPublishToACopiedFolder(t *testing.T) {
	s, _ := NewStore(t.TempDir())
	a, _ := storePub(t, s, "", "one")
	storePub(t, s, a.ID, "two")
	copyID := "aaaaaaaaaaaa"
	if err := os.CopyFS(filepath.Join(s.dir, copyID), os.DirFS(filepath.Join(s.dir, a.ID))); err != nil {
		t.Fatal(err)
	}
	if _, err := storePub(t, s, copyID, "to the copy"); err == nil || !strings.Contains(err.Error(), "copied folder") {
		t.Errorf("published to a copy: %v", err)
	}
	if b, _ := os.ReadFile(filepath.Join(s.dir, a.ID, "v2", "index.html")); string(b) != "two" {
		t.Errorf("the original's v2: %q", b)
	}
	if m, _ := s.Get(a.ID); m.Version != 2 {
		t.Errorf("the original's version: %d", m.Version)
	}
}

// Import leaves a folder that has files but lost its meta.json (start says it's kept for a person): it may
// hold versions newer than the backup. An empty one (a crashed first publish) is replaced.
func TestImportLeavesAMetalessFolder(t *testing.T) {
	s, _ := NewStore(t.TempDir())
	m, _ := storePub(t, s, "", "one")
	var z bytes.Buffer
	if _, err := s.Export(&z); err != nil {
		t.Fatal(err)
	}
	storePub(t, s, m.ID, "two, in no backup")
	os.Remove(filepath.Join(s.dir, m.ID, "meta.json"))
	res, err := s.Import(bytes.NewReader(z.Bytes()), int64(z.Len()), true)
	if err != nil || res.Failed[m.ID] == "" {
		t.Errorf("import: %+v %v", res, err)
	}
	if b, _ := os.ReadFile(filepath.Join(s.dir, m.ID, "v2", "index.html")); string(b) != "two, in no backup" {
		t.Errorf("v2 after the import: %q", b)
	}
	os.RemoveAll(filepath.Join(s.dir, m.ID))
	os.Mkdir(filepath.Join(s.dir, m.ID), 0o700)
	if res, err := s.Import(bytes.NewReader(z.Bytes()), int64(z.Len()), true); err != nil || len(res.Added) != 1 {
		t.Errorf("into an empty folder: %+v %v", res, err)
	}
}

// A delete makes its move durable (the data folder synced), as publish and import do: after a power loss
// the artifact doesn't come back without its links.
func TestDeleteSyncs(t *testing.T) {
	s, _ := NewStore(t.TempDir())
	m, _ := storePub(t, s, "", "one")
	var synced []string
	defer func(f func(string) error) { syncDir = f }(syncDir)
	syncDir = func(d string) error { synced = append(synced, d); return nil }
	if err := s.Delete(m.ID, 1); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(synced, s.dir) {
		t.Errorf("synced: %q", synced)
	}
}

// A start empties .tmp but keeps the folder: on a full disk it couldn't be made again, and the service
// wouldn't start (to let anything be deleted).
func TestStartKeepsTmp(t *testing.T) {
	dir := t.TempDir()
	s, _ := NewStore(dir)
	os.WriteFile(filepath.Join(s.dir, ".tmp", "left"), []byte("x"), 0o600)
	before, _ := os.Stat(filepath.Join(dir, ".tmp"))
	if _, err := NewStore(dir); err != nil {
		t.Fatal(err)
	}
	after, err := os.Stat(filepath.Join(dir, ".tmp"))
	if ents, _ := os.ReadDir(filepath.Join(dir, ".tmp")); err != nil || !os.SameFile(before, after) || len(ents) != 0 {
		t.Errorf("same folder %v, %d left: %v", err == nil && os.SameFile(before, after), len(ents), err)
	}
}

// A file kept into later versions (keep_files) counts once toward a bot's quota, as it takes the disk once;
// on a disk without hard links it is copied, and counts each time.
func TestKeptFilesCountOnce(t *testing.T) {
	for _, links := range []bool{true, false} {
		if !links {
			defer func(f func(string, string) error, free func(string) (int64, bool)) { hardLink, FreeSpace = f, free }(hardLink, FreeSpace)
			hardLink = func(string, string) error { return syscall.ENOTSUP }
			FreeSpace = func(string) (int64, bool) { return 1 << 50, true } // the copies' room check passes on any machine
		}
		s, err := NewStore(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		pub := func(id string, files map[string]string) *Meta {
			m, err := s.Publish(&Meta{ID: id, Title: "t", Bot: true, Creator: "n-bot1", KeepFiles: id != ""}, func(put func(string, io.Reader) error) error {
				for name, body := range files {
					if err := put(name, strings.NewReader(body)); err != nil {
						return err
					}
				}
				return nil
			})
			if err != nil {
				t.Fatal(err)
			}
			return m
		}
		big := strings.Repeat("v", 10000)
		m := pub("", map[string]string{"video.mp4": big, "index.html": "1"})
		for range 3 {
			m = pub(m.ID, map[string]string{"index.html": "2"})
		}
		got, want := s.usedBy("n-bot1"), int64(10000)
		if !links {
			want = 40000
		}
		if got < want || got > want+2000 { // and meta.json
			t.Errorf("hard links %v: %d bytes counted, want about %d", links, got, want)
		}
		if f, err := s.Open(m.ID, 4, "video.mp4"); err != nil {
			t.Errorf("hard links %v: the kept file: %v", links, err)
		} else {
			f.Close()
		}
	}
}

// A bot publishes until its artifacts reach botQuota: the publish that crosses it still lands, then nothing
// more until some are deleted (ErrBotFull). Another bot, and a person, aren't held up by it. (Was part of
// server's TestBotLimits, which still checks the answers: 413, 507, and over MCP.)
func TestBotQuota(t *testing.T) {
	defer func(q int64) { botQuota = q }(botQuota)
	botQuota = 1500
	s := newTestStore(t)
	up := func(bot bool, creator string, size int) error {
		_, err := s.Publish(&Meta{CreatedBy: "local", Bot: bot, Creator: creator}, func(put func(string, io.Reader) error) error {
			return put("a.html", strings.NewReader(strings.Repeat("x", size)))
		})
		return err
	}
	if err := up(true, "n-bot1", 600); err != nil {
		t.Errorf("a bot's first: %v", err)
	}
	if err := up(true, "n-bot1", 600); err != nil { // past 1500, with the meta.json files
		t.Errorf("a bot's second: %v", err)
	}
	if err := up(true, "n-bot1", 1); !errors.Is(err, ErrBotFull) {
		t.Errorf("a bot over its quota: %v", err)
	}
	if err := up(true, "n-bot2", 1); err != nil {
		t.Errorf("another bot: %v", err)
	}
	if err := up(false, "", 2000); err != nil {
		t.Errorf("a person: %v", err)
	}
}

// A disk error is logged as one line, quoted: a file name can hold a newline. (Was part of server's
// TestLogLinesQuoted.)
func TestPathlessLogQuoted(t *testing.T) {
	buf := captureLog(t)
	forged := "a.html\n2026/01/01 00:00:00 audit: forged"
	pathless(&fs.PathError{Op: "open", Path: "/d/" + forged, Err: fs.ErrPermission})
	if strings.Count(buf.String(), "\n") != 1 || strings.Count(buf.String(), "audit: forged") != 1 { // one line
		t.Errorf("log:\n%s", buf.String())
	}
}

// On a disk without hard links, a kept file is copied: that room is checked too, as the upload's was.
func TestKeptCopyNeedsRoom(t *testing.T) {
	defer func(f func(string, string) error, free func(string) (int64, bool)) { hardLink, FreeSpace = f, free }(hardLink, FreeSpace)
	hardLink = func(string, string) error { return syscall.ENOTSUP }
	// room for what is sent, not for the copy: fixed, as tests running beside this one free and take room
	FreeSpace = func(string) (int64, bool) { return DiskSpare + 1<<19, true }
	s, err := NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	pub := func(id string, files map[string]string) (*Meta, error) {
		return s.Publish(&Meta{ID: id, Title: "t", KeepFiles: id != ""}, func(put func(string, io.Reader) error) error {
			for name, body := range files {
				if err := put(name, strings.NewReader(body)); err != nil {
					return err
				}
			}
			return nil
		})
	}
	m, err := pub("", map[string]string{"video.mp4": strings.Repeat("v", 1<<20), "index.html": "1"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pub(m.ID, map[string]string{"index.html": "2"}); err != ErrDiskFull {
		t.Errorf("published: %v", err)
	}
	if m, _ := s.Get(m.ID); m.Version != 1 {
		t.Errorf("version %d", m.Version)
	}
}

// A kept file named as a folder that was sent (a, and a/x.txt) is the sender's mistake, said as one: not a disk fault (500)
func TestKeptFileClashesWithSentFolder(t *testing.T) {
	s, err := NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	pub := func(id, name string) (*Meta, error) {
		return s.Publish(&Meta{ID: id, Title: "t", KeepFiles: id != ""}, func(put func(string, io.Reader) error) error {
			return put(name, strings.NewReader("x"))
		})
	}
	m, err := pub("", "a")
	if err != nil {
		t.Fatal(err)
	}
	_, err = pub(m.ID, "a/x.txt")
	if err == nil || !strings.Contains(err.Error(), "duplicate file name: a") {
		t.Fatalf("got %v", err)
	}
	var le *os.LinkError
	if errors.As(err, &le) {
		t.Errorf("a link error, which the server answers as a disk fault: %v", err)
	}
}

// A write that brings the disk under DiskSpare stops, wherever it comes from (an upload whose size wasn't known,
// or two at once each checked for its own size only): nothing is published, nothing left in .tmp.
func TestUploadStopsWhenDiskFills(t *testing.T) {
	defer func(f func(string) (int64, bool), every int64) { FreeSpace, roomEvery = f, every }(FreeSpace, roomEvery)
	roomEvery = 1 << 10
	FreeSpace = func(string) (int64, bool) { return DiskSpare - 1, true } // another write took the room meanwhile
	s, err := NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	// many files, each under roomEvery: the upload is watched as a whole
	_, err = s.Publish(&Meta{Title: "t"}, func(put func(string, io.Reader) error) error {
		for i := range 16 {
			if err := put(fmt.Sprintf("f%d.bin", i), strings.NewReader(strings.Repeat("x", 512))); err != nil {
				return err
			}
		}
		return nil
	})
	if err != ErrDiskFull {
		t.Fatalf("published: %v", err)
	}
	if list, _ := s.List("", "", ""); len(list) != 0 {
		t.Errorf("%d published", len(list))
	}
	if left, _ := os.ReadDir(filepath.Join(s.dir, ".tmp")); len(left) != 0 {
		t.Errorf(".tmp holds %d", len(left))
	}
}

// The files of a version are counted before each is made: empty ones cost no bytes, but a file each.
func TestVersionFilesBounded(t *testing.T) {
	s, err := NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	made := 0
	_, err = s.Publish(&Meta{Title: "t"}, func(put func(string, io.Reader) error) error {
		for i := range MaxFiles + 5 {
			if err := put(fmt.Sprintf("f%d", i), strings.NewReader("")); err != nil {
				return err
			}
			made++
		}
		return nil
	})
	if err != ErrVersionFiles || made != MaxFiles {
		t.Fatalf("%v, %d made", err, made)
	}
}

// Two publishes of one bot at once both pass the quota check before their files are written: the one that
// commits second is refused, under the lock.
func TestBotQuotaCheckedAtCommit(t *testing.T) {
	defer func(q int64) { botQuota = q }(botQuota)
	botQuota = 1000
	s, err := NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	pub := func(body string, during func()) error {
		_, err := s.Publish(&Meta{Title: "t", Bot: true, Creator: "n-bot1"}, func(put func(string, io.Reader) error) error {
			if during != nil {
				during()
			}
			return put("a.html", strings.NewReader(body))
		})
		return err
	}
	var other error
	err = pub("x", func() { other = pub(strings.Repeat("y", 1200), nil) }) // lands while this one is writing
	if other != nil || err != ErrBotFull {
		t.Errorf("the other: %v; this one: %v", other, err)
	}
}
