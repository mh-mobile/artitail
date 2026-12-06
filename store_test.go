package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestLegacyMetaBackfill(t *testing.T) {
	a, _, _ := newTestApp(t)
	id := "0123456789ab"
	os.MkdirAll(filepath.Join(a.store.dir, id), 0o755)
	os.WriteFile(filepath.Join(a.store.dir, id, "meta.json"), []byte(`{"id":"`+id+`","title":"old","entry":"index.html","version":1,"files":["index.html"]}`), 0o644)
	m, err := a.store.Get(id)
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

// Uppercase ids must not alias the real (lowercase) artifact on case-insensitive disks.
func TestIDCaseAlias(t *testing.T) {
	a, app, _ := newTestApp(t)
	var out struct{ Artifact Meta }
	for i := 0; i < 50 && out.Artifact.ID == strings.ToUpper(out.Artifact.ID); i++ { // an id of digits only has no other case
		body, ct := multipartBody(t, nil, map[string]string{"x.html": "x"})
		json.Unmarshal(post(app, body, ct).Body.Bytes(), &out)
	}
	if _, err := a.store.Get(strings.ToUpper(out.Artifact.ID)); err == nil {
		t.Error("uppercase id resolved to an artifact")
	}
}

func TestSearchFindsEntryName(t *testing.T) {
	a, app, _ := newTestApp(t)
	body, ct := multipartBody(t, map[string]string{"title": "Book"}, map[string]string{"book.pdf": "%PDF-1.4"})
	post(app, body, ct)
	if l, _ := a.store.List("PDF", "", ""); len(l) != 1 {
		t.Fatalf("pdf: %d", len(l))
	}
	if l, _ := a.store.List("html", "", ""); len(l) != 0 {
		t.Fatalf("html: %d", len(l))
	}
}

func TestEdit(t *testing.T) {
	a, app, _ := newTestApp(t)
	body, ct := multipartBody(t, map[string]string{"title": "Old", "description": "d", "tags": "a, b"}, map[string]string{"index.html": "x"})
	var got struct{ Artifact Meta }
	json.Unmarshal(post(app, body, ct).Body.Bytes(), &got)
	id, before := got.Artifact.ID, got.Artifact
	patch := func(id, body string, hdr ...string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("PATCH", "/api/artifacts/"+id, strings.NewReader(body))
		for i := 0; i+1 < len(hdr); i += 2 {
			r.Header.Set(hdr[i], hdr[i+1])
		}
		rec := httptest.NewRecorder()
		app.ServeHTTP(rec, r)
		return rec
	}
	// Tags replaced (trimmed, empties and repeats dropped); absent fields kept
	if rec := patch(id, `{"title":" New ","tags":[" x ","","y","x"]}`); rec.Code != 200 {
		t.Fatalf("patch: %d %s", rec.Code, rec.Body)
	}
	m, _ := a.store.Get(id)
	if m.Title != "New" || m.Description != "d" || strings.Join(m.Tags, ",") != "x,y" || m.Version != 1 || !m.Updated.Equal(before.Updated) {
		t.Fatalf("after edit: %+v", m)
	}
	// Empty clears description and tags; an empty title is refused and changes nothing
	patch(id, `{"description":"","tags":[]}`)
	if m, _ = a.store.Get(id); m.Description != "" || len(m.Tags) != 0 || m.Title != "New" {
		t.Fatalf("clear: %+v", m)
	}
	if rec := patch(id, `{"title":"  ","tags":["z"]}`); rec.Code != 400 {
		t.Fatalf("empty title: %d", rec.Code)
	}
	if m, _ = a.store.Get(id); len(m.Tags) != 0 {
		t.Fatalf("a refused edit changed tags: %v", m.Tags)
	}
	if rec := patch("0123456789ab", `{"title":"x"}`); rec.Code != 404 {
		t.Fatalf("unknown id: %d", rec.Code)
	}
	if rec := patch(id, `{"title":"x"}`, "Origin", "https://evil.example"); rec.Code != 403 {
		t.Fatalf("cross-origin: %d", rec.Code)
	}
	if rec := patch(id, `{"tag":["x"]}`); rec.Code != 400 {
		t.Fatalf("unknown field: %d", rec.Code)
	}
	if rec := patch(id, `not json`); rec.Code != 400 {
		t.Fatalf("bad body: %d", rec.Code)
	}
}

func TestDeleteVersion(t *testing.T) {
	a, app, files := newTestApp(t)
	var id string
	publish := func(content string) {
		f := map[string]string{"title": "T"}
		if id != "" {
			f["id"] = id
		}
		body, ct := multipartBody(t, f, map[string]string{"index.html": content})
		var got struct{ Artifact Meta }
		json.Unmarshal(post(app, body, ct).Body.Bytes(), &got)
		id = got.Artifact.ID
	}
	del := func(path string, hdr ...string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("DELETE", "/api/artifacts/"+id+path, nil)
		for i := 0; i+1 < len(hdr); i += 2 {
			r.Header.Set(hdr[i], hdr[i+1])
		}
		rec := httptest.NewRecorder()
		app.ServeHTTP(rec, r)
		return rec
	}
	get := func(v string) int {
		rec := httptest.NewRecorder()
		files.ServeHTTP(rec, httptest.NewRequest("GET", "/"+id+"/"+v+"/index.html", nil))
		return rec.Code
	}
	nums := func() string {
		m, _ := a.store.Get(id)
		var s []string
		for _, v := range m.Versions {
			s = append(s, fmt.Sprint(v.Version))
		}
		return fmt.Sprintf("%d:%s", m.Version, strings.Join(s, ","))
	}
	publish("one")
	publish("two")
	publish("three")

	// A middle one: the others keep their numbers, its files go
	if rec := del("/versions/2"); rec.Code != 200 {
		t.Fatalf("delete v2: %d %s", rec.Code, rec.Body)
	}
	if nums() != "3:1,3" || get("v2") != 404 || get("v3") != 200 {
		t.Fatalf("after v2: %s v2=%d v3=%d", nums(), get("v2"), get("v3"))
	}
	// Files left behind (a crash between the meta write and the removal) are still not served
	leftover := filepath.Join(a.store.dir, id, "v2")
	os.MkdirAll(leftover, 0o755)
	os.WriteFile(filepath.Join(leftover, "index.html"), []byte("two"), 0o644)
	if get("v2") != 404 {
		t.Fatal("a deleted version's leftover files were served")
	}
	// The latest: the previous becomes the latest, and its number is never used again (files are cached as immutable)
	del("/versions/3")
	if m, _ := a.store.Get(id); nums() != "1:1" || m.Entry != "index.html" || len(m.Files) != 1 {
		t.Fatalf("after v3: %s", nums())
	}
	publish("four")
	if nums() != "4:1,4" {
		t.Fatalf("a deleted number was reused: %s", nums())
	}
	// Refused: the only version, unknown or bad numbers, another origin
	del("/versions/4")
	if rec := del("/versions/1"); rec.Code != 400 || nums() != "1:1" {
		t.Fatalf("only version: %d %s", rec.Code, nums())
	}
	for _, p := range []string{"/versions/9", "/versions/0", "/versions/x", "/versions/-1"} {
		if rec := del(p); rec.Code != 404 {
			t.Fatalf("%s: %d", p, rec.Code)
		}
	}
	publish("five")
	if rec := del("/versions/1", "Origin", "https://evil.example"); rec.Code != 403 || nums() != "5:1,5" {
		t.Fatalf("cross-origin: %d %s", rec.Code, nums())
	}
}

func TestProjects(t *testing.T) {
	a, app, _ := newTestApp(t)
	pub := func(f map[string]string) *Meta {
		body, ct := multipartBody(t, f, map[string]string{"index.html": "x"})
		return publishOK(t, app, body, ct)
	}
	m1 := pub(map[string]string{"title": "a", "project": " artitail "})
	if m1.Project != "artitail" {
		t.Fatalf("new: %q", m1.Project)
	}
	// Another spelling joins the existing project
	if m := pub(map[string]string{"title": "b", "project": "ArtiTail"}); m.Project != "artitail" {
		t.Fatalf("spelling: %q", m.Project)
	}
	none := pub(map[string]string{"title": "c"})
	if none.Project != "" {
		t.Fatalf("default: %q", none.Project)
	}
	// A new version from another repository does not move it
	if m := pub(map[string]string{"id": m1.ID, "project": "other"}); m.Version != 2 || m.Project != "artitail" {
		t.Fatalf("new version: %+v", m)
	}
	for _, bad := range []string{"a\tb", strings.Repeat("p", 65)} {
		body, ct := multipartBody(t, map[string]string{"title": "x", "project": bad}, map[string]string{"index.html": "x"})
		if rec := post(app, body, ct); rec.Code != 400 {
			t.Errorf("project %q: %d", bad, rec.Code)
		}
	}

	list := func(q, project string) int {
		l, err := a.store.List(q, "", project)
		if err != nil {
			t.Fatal(err)
		}
		return len(l)
	}
	if list("", "ARTITAIL") != 2 || list("", "other") != 0 || list("", "") != 3 || list("artitail", "") != 2 {
		t.Fatal("list filter")
	}

	patch := func(body string) int {
		r := httptest.NewRequest("PATCH", "/api/artifacts/"+none.ID, strings.NewReader(body))
		rec := httptest.NewRecorder()
		app.ServeHTTP(rec, r)
		return rec.Code
	}
	if c := patch(`{"project":"Artitail"}`); c != 200 {
		t.Fatalf("move: %d", c)
	}
	if m, _ := a.store.Get(none.ID); m.Project != "artitail" {
		t.Fatalf("moved: %q", m.Project)
	}
	if c := patch(`{"project":"x\u0000"}`); c != 400 {
		t.Fatalf("bad move: %d", c)
	}
	if c := patch(`{"title":"t"}`); c != 200 {
		t.Fatal("title edit")
	}
	if m, _ := a.store.Get(none.ID); m.Project != "artitail" {
		t.Fatalf("an edit without project moved it: %q", m.Project)
	}
	patch(`{"project":""}`)
	if m, _ := a.store.Get(none.ID); m.Project != "" {
		t.Fatalf("clear: %q", m.Project)
	}
}

// An artifact can change its own project's case; a restored one joins the spelling here.
func TestProjectSpellingNotItself(t *testing.T) {
	a, app, _ := newTestApp(t)
	body, ct := multipartBody(t, map[string]string{"title": "a", "project": "artitail"}, map[string]string{"index.html": "x"})
	m := publishOK(t, app, body, ct)
	p := "ArtiTail"
	if e, err := a.store.Edit(m.ID, device{}, nil, nil, nil, &p); err != nil || e.Project != "ArtiTail" {
		t.Errorf("its own case: %v %+v", err, e)
	}
	z := buildZip(map[string]string{badID + "/meta.json": backupMeta(badID, func(m *Meta) { m.Project = "ARTITAIL" }, "index.html"), badID + "/v1/index.html": "x"})
	if _, err := a.store.Import(bytes.NewReader(z), int64(len(z)), true); err != nil {
		t.Fatal(err)
	}
	if r, _ := a.store.Get(badID); r == nil || r.Project != "ArtiTail" {
		t.Errorf("restored: %+v", r)
	}
}

// Two first publishes of one project, spelled differently and at the same time, store one spelling.
func TestProjectSpelledOnceWhenPublishedTogether(t *testing.T) {
	a, _, _ := newTestApp(t)
	var synced atomic.Int32
	defer func(f func(*os.File) error) { fsync = f }(fsync)
	fsync = func(*os.File) error { synced.Add(1); return nil }
	a.store.mu.Lock() // both get as far as the lock
	var wg sync.WaitGroup
	for _, p := range []string{"ArtiTail", "artitail"} {
		wg.Go(func() {
			if _, err := a.store.Publish(&Meta{Title: p, Project: p}, func(put func(string, io.Reader) error) error {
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
	a.store.mu.Unlock()
	wg.Wait()
	l, _ := a.store.List("", "", "")
	if len(l) != 2 || l[0].Project != l[1].Project {
		for _, m := range l {
			t.Errorf("published in %q", m.Project)
		}
	}
}

// Deleting moves the artifact aside first: a removal that fails partway leaves no listed, half-deleted artifact.
func TestDeleteMovesAside(t *testing.T) {
	a, app, _ := newTestApp(t)
	m := publish(t, app, "", map[string]string{"a.html": "x", "sub/b.txt": "y"})
	stuck := filepath.Join(a.store.dir, m.ID, "v1", "sub")
	os.Chmod(stuck, 0o500) // its file can't be removed
	t.Cleanup(func() {
		filepath.WalkDir(a.store.dir, func(p string, d fs.DirEntry, _ error) error { os.Chmod(p, 0o755); return nil })
	})
	if err := a.store.Delete(m.ID, 1); err != nil {
		t.Fatal(err)
	}
	if _, err := a.store.Get(m.ID); !errors.Is(err, errNotFound) {
		t.Errorf("still there: %v", err)
	}
	if _, err := os.Stat(filepath.Join(a.store.dir, m.ID)); err == nil {
		t.Error("its folder is still in the data folder")
	}
}

// Nothing is written for a version deleted meanwhile (a thumbnail would stay behind).
func TestInArtifactNeedsTheVersion(t *testing.T) {
	a, app, _ := newTestApp(t)
	m := publish(t, app, "", map[string]string{"a.html": "x"})
	publish(t, app, m.ID, map[string]string{"a.html": "y"})
	if _, err := a.store.DeleteVersion(m.ID, 1); err != nil {
		t.Fatal(err)
	}
	ran := 0
	a.store.inArtifact(m.ID, 1, func() { ran++ })
	a.store.inArtifact(m.ID, 2, func() { ran += 10 })
	if ran != 10 {
		t.Errorf("ran %d", ran)
	}
}

// Names this disk takes as one (σ and ς on a Mac; foldName keeps them apart) are refused, never written over each other.
func TestPublishRefusesNamesTheDiskFolds(t *testing.T) {
	a, app, _ := newTestApp(t)
	probe := t.TempDir()
	os.WriteFile(filepath.Join(probe, "σ"), nil, 0o644)
	if _, err := os.Stat(filepath.Join(probe, "ς")); err != nil {
		t.Skip("this disk tells σ and ς apart")
	}
	if foldName("σ.txt") == foldName("ς.txt") {
		t.Fatal("foldName folds them now: this test no longer reaches the disk's own check")
	}
	body, ct := multipartBody(t, nil, map[string]string{"σ.txt": "one", "ς.txt": "two"})
	if rec := post(app, body, ct); rec.Code != 400 || !strings.Contains(rec.Body.String(), "duplicate file name") {
		t.Errorf("%d %s", rec.Code, rec.Body)
	}
	if l, _ := a.store.List("", "", ""); len(l) != 0 {
		t.Errorf("published: %+v", l[0].Files)
	}
	if left, _ := os.ReadDir(filepath.Join(a.store.dir, ".tmp")); len(left) != 0 {
		t.Errorf("left in .tmp: %v", left)
	}
}

// A publish whose meta can't be written leaves no version folder; what a crash or a failed removal left is
// cleared at the next start, and so are thumbnails of the old kind (thumb-v<N>); listed versions are kept.
func TestUnlistedVersionsCleared(t *testing.T) {
	a, app, _ := newTestApp(t)
	m := publish(t, app, "", map[string]string{"a.html": "1"})
	publish(t, app, m.ID, map[string]string{"a.html": "2"})
	dir := filepath.Join(a.store.dir, m.ID)
	os.Mkdir(filepath.Join(dir, "meta.json.tmp"), 0o755) // the meta write fails
	body, ct := multipartBody(t, map[string]string{"id": m.ID}, map[string]string{"a.html": "3"})
	if rec := post(app, body, ct); rec.Code < 400 {
		t.Fatalf("published: %d", rec.Code)
	}
	if _, err := os.Stat(filepath.Join(dir, "v3")); err == nil {
		t.Error("the failed version's folder stayed")
	}
	os.Remove(filepath.Join(dir, "meta.json.tmp"))

	for _, f := range []string{"v7/a.html", "thumb2-v7.jpg", "thumb2-v7.failed", "thumb2-v2.jpg", "thumb-v2.jpg", "thumb-v7.failed", "v3.bak/a.html", "v07/a.html", "thumb2-v7.jpg.keep"} {
		os.MkdirAll(filepath.Dir(filepath.Join(dir, f)), 0o755)
		os.WriteFile(filepath.Join(dir, f), nil, 0o644)
	}
	// A copy of the folder from before v2, under another id: its meta is the original's, without v2
	old, _ := json.Marshal(&Meta{ID: m.ID, Title: "t", Entry: "a.html", Version: 1, Files: []string{"a.html"}, Versions: []VersionInfo{{Version: 1, Entry: "a.html", Files: []string{"a.html"}}}})
	os.MkdirAll(filepath.Join(a.store.dir, badID, "v1"), 0o755)
	os.WriteFile(filepath.Join(a.store.dir, badID, "meta.json"), old, 0o644)
	if _, err := NewStore(a.store.dir); err != nil {
		t.Fatal(err)
	}
	var left []string
	ents, _ := os.ReadDir(dir)
	for _, e := range ents {
		left = append(left, e.Name())
	}
	if strings.Join(left, " ") != "meta.json thumb2-v2.jpg thumb2-v7.jpg.keep v07 v1 v2 v3.bak" {
		t.Errorf("left: %v", left)
	}
}

// A new artifact's folder appears whole, with its meta: a crash mid-publish can't leave one without it (neither
// listed nor backed up). Watched while artifacts are published.
func TestNewArtifactAppearsWhole(t *testing.T) {
	a, app, _ := newTestApp(t)
	done, seen := make(chan struct{}), make(chan string, 1)
	go func() {
		defer close(seen)
		for {
			select {
			case <-done:
				return
			default:
			}
			ents, _ := os.ReadDir(a.store.dir)
			for _, e := range ents {
				dir := filepath.Join(a.store.dir, e.Name())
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
		publish(t, app, "", map[string]string{"a.html": "x"})
	}
	close(done)
	if id, ok := <-seen; ok {
		t.Errorf("%s was there without its meta", id)
	}
}

// A folder of files without meta (a crash mid-publish used to leave one) isn't quietly left out of a backup:
// Export names it. At the next start an empty one is removed; one with files is kept, and the log says so.
func TestFolderWithoutMeta(t *testing.T) {
	a, app, _ := newTestApp(t)
	publish(t, app, "", map[string]string{"a.html": "x"})
	const empty, files = "aaaaaaaaaaaa", "bbbbbbbbbbbb"
	os.Mkdir(filepath.Join(a.store.dir, empty), 0o700)
	os.MkdirAll(filepath.Join(a.store.dir, files, "v1"), 0o700)
	os.WriteFile(filepath.Join(a.store.dir, files, "v1", "a.html"), []byte("x"), 0o600)
	if _, err := a.store.Export(io.Discard); err == nil || strings.Contains(err.Error(), empty) || !strings.Contains(err.Error(), files) {
		t.Errorf("export: %v", err)
	}
	buf := captureLog(t)
	if _, err := NewStore(a.store.dir); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(a.store.dir, empty)); err == nil {
		t.Error("the empty folder stayed")
	}
	if _, err := os.Stat(filepath.Join(a.store.dir, files, "v1", "a.html")); err != nil {
		t.Error("the folder with files was removed")
	}
	if !strings.Contains(buf.String(), files+" has files but no meta.json") {
		t.Errorf("log: %s", buf)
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
	a, app, _ := newTestApp(t)
	failSync(t, func(d string) bool { return strings.HasPrefix(filepath.Base(d), "new-") })
	body, ct := multipartBody(t, nil, map[string]string{"a.html": "x"})
	if rec := post(app, body, ct); rec.Code < 400 {
		t.Errorf("published: %d", rec.Code)
	}
	if ents, _ := os.ReadDir(a.store.dir); len(ents) != 1 { // .tmp
		t.Errorf("in the data folder: %v", ents)
	}
}

// A deleted version's files stay while the meta that unlists it may not survive a power loss (its folder's sync
// failed): the version would come back without them. The next start removes them.
func TestDeleteVersionKeepsFilesUntilSynced(t *testing.T) {
	a, app, _ := newTestApp(t)
	m := publish(t, app, "", map[string]string{"a.html": "1"})
	publish(t, app, m.ID, map[string]string{"a.html": "2"})
	dir := filepath.Join(a.store.dir, m.ID)
	stop := failSync(t, func(d string) bool { return d == dir })
	if got, err := a.store.DeleteVersion(m.ID, 2); err != nil || got.Version != 1 {
		t.Fatalf("%v %+v", err, got)
	}
	if _, err := os.Stat(filepath.Join(dir, "v2", "a.html")); err != nil {
		t.Errorf("removed before its delete was synced: %v", err)
	}
	stop()
	if _, err := NewStore(a.store.dir); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "v2")); err == nil {
		t.Error("still there after a start")
	}
}

// Every file and folder of a version is on the disk before the meta that lists it, so a power loss can't
// leave a listed version with missing or empty files. Publishing and importing.
func TestSyncedBeforeListed(t *testing.T) {
	a, app, _ := newTestApp(t)
	m := publish(t, app, "", map[string]string{"a.html": "1"})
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
	listed = func() bool { cur, _ := a.store.Get(m.ID); return cur.Version == 2 }
	publish(t, app, m.ID, map[string]string{"a.html": "2", "sub/b.txt": "3"})
	check("publish", "a.html", "sub", "sub/b.txt")

	synced = nil
	listed = func() bool { _, err := a.store.Get(badID); return err == nil }
	z := buildZip(map[string]string{badID + "/meta.json": backupMeta(badID, nil, "sub/b.txt"), badID + "/v1/sub/b.txt": "x"})
	if res, err := a.store.Import(bytes.NewReader(z), int64(len(z)), true); err != nil || len(res.Added) != 1 {
		t.Fatalf("import: %v %+v", err, res)
	}
	check("import", "v1", "v1/sub", "v1/sub/b.txt", "meta.json")
}

// What the service writes is for this user only: metas and the share links (their tokens) 0600, folders 0700.
// Published, deleted and imported alike.
func TestWritesArePrivate(t *testing.T) {
	a, app, _ := newShareApp(t)
	m := publish(t, app, "", map[string]string{"sub/a.html": "x"})
	makeShare(t, app, m.ID, `{"days":1}`)
	var zip bytes.Buffer
	if _, err := a.store.Export(&zip); err != nil {
		t.Fatal(err)
	}
	other := publish(t, app, "", map[string]string{"b.html": "x"})
	if err := a.store.Delete(other.ID, 1); err != nil {
		t.Fatal(err)
	}
	b, _, _ := newTestApp(t)
	if _, err := b.store.Import(bytes.NewReader(zip.Bytes()), int64(zip.Len()), true); err != nil {
		t.Fatal(err)
	}
	check := func(d, p string, want fs.FileMode) {
		if st, err := os.Stat(filepath.Join(d, p)); err != nil {
			t.Error(err)
		} else if st.Mode().Perm() != want {
			t.Errorf("%s: %v, want %v", p, st.Mode().Perm(), want)
		}
	}
	for _, d := range []string{a.store.dir, b.store.dir} {
		for p, want := range map[string]fs.FileMode{
			m.ID: 0o700, m.ID + "/v1": 0o700, m.ID + "/v1/sub": 0o700, m.ID + "/v1/sub/a.html": 0o600, m.ID + "/meta.json": 0o600, ".tmp": 0o700,
		} {
			check(d, p, want)
		}
	}
	for p, want := range map[string]fs.FileMode{".shares.json": 0o600, ".deleted": 0o700, ".deleted/" + other.ID: 0o600} {
		check(a.store.dir, p, want)
	}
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
	if _, err := storePub(t, s, copyID, "to the copy"); err == nil || !strings.Contains(err.Error(), "copy") {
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

// Photos sent without a title: the artifact is named after its entry, the photo the viewer opens on (image.jpg,
// not image-2.jpg, first by name), and its row and thumbnail lead with it.
func TestPhotosTitleAndLead(t *testing.T) {
	s, _ := NewStore(t.TempDir())
	m, err := s.Publish(&Meta{}, func(put func(string, io.Reader) error) error {
		for _, f := range []string{"image-10.jpg", "image-2.jpg", "image.jpg", "notes.txt"} {
			if err := put(f, strings.NewReader("x")); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if m.Entry != "image.jpg" || m.Title != "image.jpg" || listRowOf(m).Image != "image.jpg" {
		t.Errorf("entry %q, title %q, row image %q", m.Entry, m.Title, listRowOf(m).Image)
	}
	if i := leadImage("notes.txt", m.Files); i < 0 || m.Files[i] != "image-10.jpg" { // no image entry: the first
		t.Errorf("lead without an image entry: %d", i)
	}
}
