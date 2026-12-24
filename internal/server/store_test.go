package server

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
	"strings"
	"testing"

	"artitail/internal/store"
)

// Uppercase ids must not alias the real (lowercase) artifact on case-insensitive disks.
func TestIDCaseAlias(t *testing.T) {
	a, app, _ := newTestApp(t)
	var out struct{ Artifact store.Meta }
	for i := 0; i < 50 && out.Artifact.ID == strings.ToUpper(out.Artifact.ID); i++ { // an id of digits only has no other case
		body, ct := multipartBody(t, nil, map[string]string{"x.html": "x"})
		json.Unmarshal(post(app, body, ct).Body.Bytes(), &out)
	}
	if _, err := a.Store.Get(strings.ToUpper(out.Artifact.ID)); err == nil {
		t.Error("uppercase id resolved to an artifact")
	}
}

func TestSearchFindsEntryName(t *testing.T) {
	a, app, _ := newTestApp(t)
	body, ct := multipartBody(t, map[string]string{"title": "Book"}, map[string]string{"book.pdf": "%PDF-1.4"})
	post(app, body, ct)
	if l, _ := a.Store.List("PDF", "", ""); len(l) != 1 {
		t.Fatalf("pdf: %d", len(l))
	}
	if l, _ := a.Store.List("html", "", ""); len(l) != 0 {
		t.Fatalf("html: %d", len(l))
	}
}

func TestEdit(t *testing.T) {
	a, app, _ := newTestApp(t)
	body, ct := multipartBody(t, map[string]string{"title": "Old", "description": "d", "tags": "a, b"}, map[string]string{"index.html": "x"})
	var got struct{ Artifact store.Meta }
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
	m, _ := a.Store.Get(id)
	if m.Title != "New" || m.Description != "d" || strings.Join(m.Tags, ",") != "x,y" || m.Version != 1 || !m.Updated.Equal(before.Updated) {
		t.Fatalf("after edit: %+v", m)
	}
	// With the tags as they were shown (tags_was): what was added and taken off, done to those there now
	for _, c := range []struct{ now, was, tags, want string }{
		{`["x","y","bot"]`, `["x","y"]`, `["y","z"]`, "y,bot,z"}, // another added meanwhile stays
		{`["x"]`, `["x","y"]`, `["x","y","z"]`, "x,z"},           // and one taken off isn't put back
		{`["bot"]`, `[]`, `["z"]`, "bot,z"},                      // shown with none
		{`["x","bot"]`, `["x"]`, `[]`, "bot"},
		{`["x","y"]`, `["x","y"]`, `["y","x"]`, "y,x"}, // nothing changed meanwhile: in the order sent
	} {
		patch(id, `{"tags":`+c.now+`}`)
		rec := patch(id, `{"tags":`+c.tags+`,"tags_was":`+c.was+`}`)
		if m, _ = a.Store.Get(id); rec.Code != 200 || strings.Join(m.Tags, ",") != c.want {
			t.Errorf("%+v: %d %q", c, rec.Code, m.Tags)
		}
	}
	// Empty clears description and tags; an empty title is refused and changes nothing
	patch(id, `{"description":"","tags":[]}`)
	if m, _ = a.Store.Get(id); m.Description != "" || len(m.Tags) != 0 || m.Title != "New" {
		t.Fatalf("clear: %+v", m)
	}
	if rec := patch(id, `{"title":"  ","tags":["z"]}`); rec.Code != 400 {
		t.Fatalf("empty title: %d", rec.Code)
	}
	if m, _ = a.Store.Get(id); len(m.Tags) != 0 {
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
		var got struct{ Artifact store.Meta }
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
		m, _ := a.Store.Get(id)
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
	leftover := filepath.Join(a.Store.Dir(), id, "v2")
	os.MkdirAll(leftover, 0o755)
	os.WriteFile(filepath.Join(leftover, "index.html"), []byte("two"), 0o644)
	if get("v2") != 404 {
		t.Fatal("a deleted version's leftover files were served")
	}
	// The latest: the previous becomes the latest, and its number is never used again (files are cached as immutable)
	del("/versions/3")
	if m, _ := a.Store.Get(id); nums() != "1:1" || m.Entry != "index.html" || len(m.Files) != 1 {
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
	pub := func(f map[string]string) *store.Meta {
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
		l, err := a.Store.List(q, "", project)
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
	if m, _ := a.Store.Get(none.ID); m.Project != "artitail" {
		t.Fatalf("moved: %q", m.Project)
	}
	if c := patch(`{"project":"x\u0000"}`); c != 400 {
		t.Fatalf("bad move: %d", c)
	}
	if c := patch(`{"title":"t"}`); c != 200 {
		t.Fatal("title edit")
	}
	if m, _ := a.Store.Get(none.ID); m.Project != "artitail" {
		t.Fatalf("an edit without project moved it: %q", m.Project)
	}
	patch(`{"project":""}`)
	if m, _ := a.Store.Get(none.ID); m.Project != "" {
		t.Fatalf("clear: %q", m.Project)
	}
}

// An artifact can change its own project's case; a restored one joins the spelling here.
func TestProjectSpellingNotItself(t *testing.T) {
	a, app, _ := newTestApp(t)
	body, ct := multipartBody(t, map[string]string{"title": "a", "project": "artitail"}, map[string]string{"index.html": "x"})
	m := publishOK(t, app, body, ct)
	p := "ArtiTail"
	if e, err := a.Store.Edit(m.ID, store.Device{}, nil, nil, nil, &p, nil); err != nil || e.Project != "ArtiTail" {
		t.Errorf("its own case: %v %+v", err, e)
	}
	z := buildZip(map[string]string{badID + "/meta.json": backupMeta(badID, func(m *store.Meta) { m.Project = "ARTITAIL" }, "index.html"), badID + "/v1/index.html": "x"})
	if _, err := a.Store.Import(bytes.NewReader(z), int64(len(z)), true); err != nil {
		t.Fatal(err)
	}
	if r, _ := a.Store.Get(badID); r == nil || r.Project != "ArtiTail" {
		t.Errorf("restored: %+v", r)
	}
}

// Deleting moves the artifact aside first: a removal that fails partway leaves no listed, half-deleted artifact.
func TestDeleteMovesAside(t *testing.T) {
	a, app, _ := newTestApp(t)
	m := publish(t, app, "", map[string]string{"a.html": "x", "sub/b.txt": "y"})
	stuck := filepath.Join(a.Store.Dir(), m.ID, "v1", "sub")
	os.Chmod(stuck, 0o500) // its file can't be removed
	t.Cleanup(func() {
		filepath.WalkDir(a.Store.Dir(), func(p string, d fs.DirEntry, _ error) error { os.Chmod(p, 0o755); return nil })
	})
	if err := a.Store.Delete(m.ID, 1); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Store.Get(m.ID); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("still there: %v", err)
	}
	if _, err := os.Stat(filepath.Join(a.Store.Dir(), m.ID)); err == nil {
		t.Error("its folder is still in the data folder")
	}
}

// Nothing is written for a version deleted meanwhile (a thumbnail would stay behind).
func TestInArtifactNeedsTheVersion(t *testing.T) {
	a, app, _ := newTestApp(t)
	m := publish(t, app, "", map[string]string{"a.html": "x"})
	publish(t, app, m.ID, map[string]string{"a.html": "y"})
	if _, err := a.Store.DeleteVersion(m.ID, 1); err != nil {
		t.Fatal(err)
	}
	ran := 0
	a.Store.InArtifact(m.ID, 1, func() { ran++ })
	a.Store.InArtifact(m.ID, 2, func() { ran += 10 })
	if ran != 10 {
		t.Errorf("ran %d", ran)
	}
}

// Names this disk takes as one (σ and ς on a Mac; store.FoldName keeps them apart) are refused, never written over each other.
func TestPublishRefusesNamesTheDiskFolds(t *testing.T) {
	a, app, _ := newTestApp(t)
	probe := t.TempDir()
	os.WriteFile(filepath.Join(probe, "σ"), nil, 0o644)
	if _, err := os.Stat(filepath.Join(probe, "ς")); err != nil {
		t.Skip("this disk tells σ and ς apart")
	}
	if store.FoldName("σ.txt") == store.FoldName("ς.txt") {
		t.Fatal("store.FoldName folds them now: this test no longer reaches the disk's own check")
	}
	body, ct := multipartBody(t, nil, map[string]string{"σ.txt": "one", "ς.txt": "two"})
	if rec := post(app, body, ct); rec.Code != 400 || !strings.Contains(rec.Body.String(), "duplicate file name") {
		t.Errorf("%d %s", rec.Code, rec.Body)
	}
	if l, _ := a.Store.List("", "", ""); len(l) != 0 {
		t.Errorf("published: %+v", l[0].Files)
	}
	if left, _ := os.ReadDir(filepath.Join(a.Store.Dir(), ".tmp")); len(left) != 0 {
		t.Errorf("left in .tmp: %v", left)
	}
}

// A publish whose meta can't be written leaves no version folder; what a crash or a failed removal left is
// cleared at the next start, and so are thumbnails of the old kind (thumb-v<N>); listed versions are kept.
func TestUnlistedVersionsCleared(t *testing.T) {
	a, app, _ := newTestApp(t)
	m := publish(t, app, "", map[string]string{"a.html": "1"})
	publish(t, app, m.ID, map[string]string{"a.html": "2"})
	dir := filepath.Join(a.Store.Dir(), m.ID)
	os.Mkdir(filepath.Join(dir, "meta.json.tmp"), 0o755) // the meta write fails
	body, ct := multipartBody(t, map[string]string{"id": m.ID}, map[string]string{"a.html": "3"})
	if rec := post(app, body, ct); rec.Code < 400 {
		t.Fatalf("published: %d", rec.Code)
	}
	if _, err := os.Stat(filepath.Join(dir, "v3")); err == nil {
		t.Error("the failed version's folder stayed")
	}
	os.Remove(filepath.Join(dir, "meta.json.tmp"))

	for _, f := range []string{"v7/a.html", "thumb3-v7.jpg", "thumb3-v7.failed", "thumb3-v2.jpg", "thumb3b-v2.jpg", "thumb3b-v7.failed", "thumb2-v2.jpg", "thumb2-v2.failed", "thumb-v2.jpg", "thumb-v7.failed", "v3.bak/a.html", "v07/a.html", "thumb3-v7.jpg.keep"} {
		os.MkdirAll(filepath.Dir(filepath.Join(dir, f)), 0o755)
		os.WriteFile(filepath.Join(dir, f), nil, 0o644)
	}
	os.WriteFile(filepath.Join(a.Store.Dir(), ".tmp", "placing-"+m.ID+"-v7"), nil, 0o600) // v7: a publish cut off
	// A copy of the folder from before v2, under another id: its meta is the original's, without v2
	old, _ := json.Marshal(&store.Meta{ID: m.ID, Title: "t", Entry: "a.html", Version: 1, Files: []string{"a.html"}, Versions: []store.VersionInfo{{Version: 1, Entry: "a.html", Files: []string{"a.html"}}}})
	os.MkdirAll(filepath.Join(a.Store.Dir(), badID, "v1"), 0o755)
	os.WriteFile(filepath.Join(a.Store.Dir(), badID, "meta.json"), old, 0o644)
	if _, err := store.NewStore(a.Store.Dir()); err != nil {
		t.Fatal(err)
	}
	var left []string
	ents, _ := os.ReadDir(dir)
	for _, e := range ents {
		left = append(left, e.Name())
	}
	if strings.Join(left, " ") != "meta.json thumb3-v2.jpg thumb3-v7.jpg.keep thumb3b-v2.jpg v07 v1 v2 v3.bak" {
		t.Errorf("left: %v", left)
	}
}

// A folder of files without meta (a crash mid-publish used to leave one) isn't quietly left out of a backup:
// Export names it. At the next start an empty one is removed; one with files is kept, and the log says so.
func TestFolderWithoutMeta(t *testing.T) {
	a, app, _ := newTestApp(t)
	publish(t, app, "", map[string]string{"a.html": "x"})
	const empty, files = "aaaaaaaaaaaa", "bbbbbbbbbbbb"
	os.Mkdir(filepath.Join(a.Store.Dir(), empty), 0o700)
	os.MkdirAll(filepath.Join(a.Store.Dir(), files, "v1"), 0o700)
	os.WriteFile(filepath.Join(a.Store.Dir(), files, "v1", "a.html"), []byte("x"), 0o600)
	if _, err := a.Store.Export(io.Discard); err == nil || strings.Contains(err.Error(), empty) || !strings.Contains(err.Error(), files) {
		t.Errorf("export: %v", err)
	}
	buf := captureLog(t)
	if _, err := store.NewStore(a.Store.Dir()); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(a.Store.Dir(), empty)); err == nil {
		t.Error("the empty folder stayed")
	}
	if _, err := os.Stat(filepath.Join(a.Store.Dir(), files, "v1", "a.html")); err != nil {
		t.Error("the folder with files was removed")
	}
	if !strings.Contains(buf.String(), files+" has files but no meta.json") {
		t.Errorf("log: %s", buf)
	}
}

// What the service writes is for this user only: metas and the share links (their tokens) 0600, folders 0700.
// Published, deleted and imported alike.
func TestWritesArePrivate(t *testing.T) {
	a, app, _ := newShareApp(t)
	m := publish(t, app, "", map[string]string{"sub/a.html": "x"})
	makeShare(t, app, m.ID, `{"days":1}`)
	var zip bytes.Buffer
	if _, err := a.Store.Export(&zip); err != nil {
		t.Fatal(err)
	}
	other := publish(t, app, "", map[string]string{"b.html": "x"})
	if err := a.Store.Delete(other.ID, 1); err != nil {
		t.Fatal(err)
	}
	b, _, _ := newTestApp(t)
	if _, err := b.Store.Import(bytes.NewReader(zip.Bytes()), int64(zip.Len()), true); err != nil {
		t.Fatal(err)
	}
	check := func(d, p string, want fs.FileMode) {
		if st, err := os.Stat(filepath.Join(d, p)); err != nil {
			t.Error(err)
		} else if st.Mode().Perm() != want {
			t.Errorf("%s: %v, want %v", p, st.Mode().Perm(), want)
		}
	}
	for _, d := range []string{a.Store.Dir(), b.Store.Dir()} {
		for p, want := range map[string]fs.FileMode{
			m.ID: 0o700, m.ID + "/v1": 0o700, m.ID + "/v1/sub": 0o700, m.ID + "/v1/sub/a.html": 0o600, m.ID + "/meta.json": 0o600, ".tmp": 0o700,
		} {
			check(d, p, want)
		}
	}
	for p, want := range map[string]fs.FileMode{".shares.json": 0o600, ".deleted": 0o700, ".deleted/" + other.ID: 0o600} {
		check(a.Store.Dir(), p, want)
	}
}

// Photos sent without a title: the artifact is named after its entry, the photo the viewer opens on (image.jpg,
// not image-2.jpg, first by name), and its row and thumbnail lead with it.
func TestPhotosTitleAndLead(t *testing.T) {
	s, _ := store.NewStore(t.TempDir())
	m, err := s.Publish(&store.Meta{}, func(put func(string, io.Reader) error) error {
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
	if m.Entry != "image.jpg" || m.Title != "image.jpg" || listRowOf(s, m).Image != "image.jpg" {
		t.Errorf("entry %q, title %q, row image %q", m.Entry, m.Title, listRowOf(s, m).Image)
	}
	if i := s.LeadImage(m.ID, store.VersionInfo{Version: 1, Entry: "notes.txt", Files: m.Files}); i < 0 || m.Files[i] != "image-10.jpg" { // no image entry: the first
		t.Errorf("lead without an image entry: %d", i)
	}
}
