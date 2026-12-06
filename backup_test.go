package main

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestBackupRoundTrip(t *testing.T) {
	a, app, _ := newTestApp(t)
	var id string
	pub := func(fields, files map[string]string) {
		if id != "" {
			fields["id"] = id
		}
		body, ct := multipartBody(t, fields, files)
		var got struct{ Artifact Meta }
		json.Unmarshal(post(app, body, ct).Body.Bytes(), &got)
		id = got.Artifact.ID
	}
	pub(map[string]string{"title": "One", "tags": "x"}, map[string]string{"index.html": "v1", "assets/a.js": "js"})
	pub(map[string]string{}, map[string]string{"index.html": "v2"})
	pub(map[string]string{}, map[string]string{"index.html": "v3"})
	a.store.DeleteVersion(id, 3) // numbers must stay unused after the trip
	first := id
	id = ""
	pub(map[string]string{"title": "Two"}, map[string]string{"photo.png": "png"})

	var zipped bytes.Buffer
	rec := httptest.NewRecorder()
	app.ServeHTTP(rec, httptest.NewRequest("GET", "/api/export", nil))
	zipped = *rec.Body
	if rec.Code != 200 || !strings.Contains(rec.Header().Get("Content-Disposition"), "attachment") {
		t.Fatalf("export: %d", rec.Code)
	}

	b, app2, files2 := newTestApp(t)
	imp := func() *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", "/api/import", bytes.NewReader(zipped.Bytes()))
		r.Header.Set("Content-Type", "application/zip")
		rec := httptest.NewRecorder()
		app2.ServeHTTP(rec, r)
		return rec
	}
	if rec := imp(); rec.Code != 200 || !strings.Contains(rec.Body.String(), `"added":["`) {
		t.Fatalf("import: %d %s", rec.Code, rec.Body)
	}
	m, err := b.store.Get(first)
	if err != nil || m.Title != "One" || m.Version != 2 || m.LastVersion != 3 || len(m.Versions) != 2 || m.Tags[0] != "x" {
		t.Fatalf("imported meta: %+v %v", m, err)
	}
	rec = httptest.NewRecorder()
	files2.ServeHTTP(rec, httptest.NewRequest("GET", "/"+first+"/v1/assets/a.js", nil))
	if rec.Body.String() != "js" {
		t.Fatalf("imported file: %q", rec.Body)
	}
	if l, _ := b.store.List("", "", ""); len(l) != 2 {
		t.Fatalf("imported %d artifacts", len(l))
	}
	// Again: nothing is overwritten
	if rec := imp(); rec.Code != 200 || !strings.Contains(rec.Body.String(), `"added":[]`) {
		t.Fatalf("re-import: %s", rec.Body)
	}
	// Another origin can't import
	r := httptest.NewRequest("POST", "/api/import", bytes.NewReader(zipped.Bytes()))
	r.Header.Set("Content-Type", "application/zip")
	r.Header.Set("Origin", "https://evil.example")
	rec = httptest.NewRecorder()
	app2.ServeHTTP(rec, r)
	if rec.Code != 403 {
		t.Fatalf("cross-origin import: %d", rec.Code)
	}
}

const badID = "0123456789ab"

func backupMeta(id string, edit func(*Meta), files ...string) string {
	m := Meta{ID: id, Title: "T", Version: 1, Entry: files[0], Files: files,
		Versions: []VersionInfo{{Version: 1, Entry: files[0], Files: files}}}
	if edit != nil {
		edit(&m)
	}
	b, _ := json.Marshal(m)
	return string(b)
}

func buildZip(entries map[string]string) []byte {
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	for name, body := range entries {
		w, _ := z.Create(name)
		w.Write([]byte(body))
	}
	z.Close()
	return buf.Bytes()
}

func TestImportRefusesBadArtifacts(t *testing.T) {
	const id, good = badID, "ffffffffffff"
	for name, entries := range map[string]map[string]string{
		"a path out of the artifact": {id + "/meta.json": backupMeta(id, nil, "../../../../evil.html"), id + "/v1/../../../../evil.html": "x"},
		"a hidden file":              {id + "/meta.json": backupMeta(id, nil, ".git/config"), id + "/v1/.git/config": "x"},
		"a listed file missing":      {id + "/meta.json": backupMeta(id, nil, "index.html")},
		"meta of another artifact":   {id + "/meta.json": backupMeta("ba9876543210", nil, "index.html"), id + "/v1/index.html": "x"},
		"not json":                   {id + "/meta.json": "{", id + "/v1/index.html": "x"},
		"a huge version number":      {id + "/meta.json": backupMeta(id, func(m *Meta) { m.LastVersion = 1 << 62 }, "index.html"), id + "/v1/index.html": "x"},
		"a long missing name":        {id + "/meta.json": backupMeta(id, nil, strings.Repeat("a", 100_000)+".html")},
		"a huge title":               {id + "/meta.json": backupMeta(id, func(m *Meta) { m.Title = strings.Repeat("t", 70_000) }, "index.html"), id + "/v1/index.html": "x"},
		"a bad project":              {id + "/meta.json": backupMeta(id, func(m *Meta) { m.Project = "a\nb" }, "index.html"), id + "/v1/index.html": "x"},
		"versions out of order":      {id + "/meta.json": backupMeta(id, func(m *Meta) { m.Versions = append(m.Versions, m.Versions[0]) }, "index.html"), id + "/v1/index.html": "x"},
	} {
		a, _, _ := newTestApp(t)
		// A good artifact after the bad one (ids are taken in order) still goes in
		entries[good+"/meta.json"] = backupMeta(good, nil, "index.html")
		entries[good+"/v1/index.html"] = "ok"
		z := buildZip(entries)
		res, err := a.store.Import(bytes.NewReader(z), int64(len(z)), true)
		if err != nil || res.Failed[id] == "" || len(res.Added) != 1 || res.Added[0] != good {
			t.Errorf("%s: %v %+v", name, err, res)
		}
		if n := len([]rune(res.Failed[id])); n > 200 {
			t.Errorf("%s: a %d-character reason", name, n)
		}
		if strings.Contains(res.Failed[id], a.store.dir) {
			t.Errorf("%s: the reason names a path here: %s", name, res.Failed[id])
		}
		if _, err := os.Stat(filepath.Join(a.store.dir, id)); err == nil {
			t.Errorf("%s: left the artifact behind", name)
		}
		if _, err := os.Stat(filepath.Join(filepath.Dir(a.store.dir), "evil.html")); err == nil {
			t.Errorf("%s: wrote outside the store", name)
		}
	}
}

func TestImportRefusesBadZips(t *testing.T) {
	for name, b := range map[string][]byte{
		"not a zip":    []byte("not a zip"),
		"no artifacts": buildZip(map[string]string{"../meta.json": "{}"}),
	} {
		a, _, _ := newTestApp(t)
		if _, err := a.store.Import(bytes.NewReader(b), int64(len(b)), true); !errors.Is(err, errBadBackup) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// Sizes are checked per artifact against the free disk: a backup may be bigger than any limit, an artifact
// may not take the disk. A declared size near 2^64, summed naively, would wrap to almost nothing.
func TestImportChecksEachArtifactsSize(t *testing.T) {
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	w, _ := z.CreateRaw(&zip.FileHeader{Name: badID + "/v1/a.html", Method: zip.Store, UncompressedSize64: 1 << 30})
	w.Write(nil)
	w, _ = z.CreateRaw(&zip.FileHeader{Name: badID + "/v1/b.html", Method: zip.Store, UncompressedSize64: 1<<64 - 1<<30})
	w.Write(nil)
	w, _ = z.Create(badID + "/meta.json")
	w.Write([]byte(backupMeta(badID, nil, "a.html", "b.html")))
	z.Close()
	a, _, _ := newTestApp(t)
	res, err := a.store.Import(bytes.NewReader(buf.Bytes()), int64(buf.Len()), true)
	if err != nil || len(res.Added) != 0 || !strings.Contains(res.Failed[badID], "large") {
		t.Errorf("a size lie: %v %+v", err, res)
	}

	defer func(d int64) { diskSpare = d }(diskSpare)
	diskSpare = 1 << 62
	b := buildZip(map[string]string{badID + "/meta.json": backupMeta(badID, nil, "index.html"), badID + "/v1/index.html": "x"})
	res, err = a.store.Import(bytes.NewReader(b), int64(len(b)), true)
	if err != nil || len(res.Added) != 0 || !strings.Contains(res.Failed[badID], "free disk") {
		t.Errorf("no room: %v %+v", err, res)
	}
}

func TestImportRestoresOddButValid(t *testing.T) {
	a, _, _ := newTestApp(t)
	id := badID
	// A crash mid-publish leaves a folder without meta; a blank title is what MCP may have stored
	os.MkdirAll(filepath.Join(a.store.dir, id, "v1"), 0o755)
	z := buildZip(map[string]string{
		id + "/meta.json":     backupMeta(id, func(m *Meta) { m.Title = "  " }, "index.html"),
		id + "/meta.json ":    "", // not a meta name
		id + "/v1/index.html": "x",
	})
	// The same meta twice in one zip
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	zr, _ := zip.NewReader(bytes.NewReader(z), int64(len(z)))
	for _, f := range zr.File {
		zw.Copy(f)
	}
	w, _ := zw.Create(id + "/meta.json")
	w.Write([]byte(backupMeta(id, func(m *Meta) { m.Title = "  " }, "index.html")))
	zw.Close()
	res, err := a.store.Import(bytes.NewReader(buf.Bytes()), int64(buf.Len()), true)
	if err != nil || len(res.Added) != 1 || len(res.Skipped) != 0 || len(res.Failed) != 0 {
		t.Fatalf("%v %+v", err, res)
	}
	if m, _ := a.store.Get(id); m.Title != "index.html" {
		t.Fatalf("title: %q", m.Title)
	}
}

// A version deleted while the backup is made is left out; one whose files are missing while it is still listed
// fails the backup and is named (not a delete: a backup without it would look complete).
func TestExportLeavesOutWhatIsGone(t *testing.T) {
	a, app, _ := newTestApp(t)
	big := string(bytes.Repeat([]byte("x"), 64<<10)) // flushes the zip's buffer while v1 is copied
	m := publish(t, app, "", map[string]string{"a.png": big})
	publish(t, app, m.ID, map[string]string{"a.png": "two"})
	publish(t, app, m.ID, map[string]string{"a.png": "three"})
	var buf bytes.Buffer
	deleting := writerFunc(func(p []byte) (int, error) {
		if buf.Len() == 0 { // the first write: v1's meta was read, v2's files not yet
			if _, err := a.store.DeleteVersion(m.ID, 2); err != nil {
				t.Error(err)
			}
		}
		return buf.Write(p)
	})
	if n, err := a.store.Export(deleting); err != nil || n != 1 {
		t.Fatalf("export: %d %v", n, err)
	}
	b, _, _ := newTestApp(t)
	b.store.Import(bytes.NewReader(buf.Bytes()), int64(buf.Len()), true)
	if r, err := b.store.Get(m.ID); err != nil || len(r.Versions) != 2 || r.Versions[0].Version != 1 || r.Versions[1].Version != 3 {
		t.Fatalf("restored: %+v %v", r, err)
	}

	os.RemoveAll(filepath.Join(a.store.dir, m.ID, "v1")) // still listed
	if _, err := a.store.Export(io.Discard); err == nil || !strings.Contains(err.Error(), m.ID+" v1") {
		t.Errorf("export without a listed version: %v", err)
	}
}

type writerFunc func([]byte) (int, error)

func (f writerFunc) Write(p []byte) (int, error) { return f(p) }

func TestBackupHTTPGuards(t *testing.T) {
	_, app, _ := newTestApp(t)
	do := func(method, path string, hdr ...string) int {
		r := httptest.NewRequest(method, path, strings.NewReader("PK"))
		for i := 0; i+1 < len(hdr); i += 2 {
			r.Header.Set(hdr[i], hdr[i+1])
		}
		rec := httptest.NewRecorder()
		app.ServeHTTP(rec, r)
		return rec.Code
	}
	if c := do("GET", "/api/export", "Sec-Fetch-Site", "same-site"); c != 403 {
		t.Errorf("export from an artifact's origin: %d", c)
	}
	if c := do("GET", "/api/export", "Sec-Fetch-Site", "same-origin"); c != 200 {
		t.Errorf("export from the app: %d", c)
	}
	if c := do("POST", "/api/export", "Origin", "http://example.org"); c != 403 {
		t.Errorf("export asked by another site: %d", c)
	}
	if c := do("GET", "/api/export?t=x", "Sec-Fetch-Site", "same-origin"); c != 404 {
		t.Errorf("export that wasn't made: %d", c)
	}
	if c := do("POST", "/api/import"); c != 415 {
		t.Errorf("import without the zip type: %d", c)
	}
	if c := do("POST", "/api/import", "Content-Type", "application/zip"); c != 400 {
		t.Errorf("import of junk: %d", c)
	}
}

// drip sends one byte every 50 ms, n bytes in all, unless stop is closed first.
type drip struct {
	n    int
	stop chan struct{}
}

func (d *drip) Read(p []byte) (int, error) {
	if d.n == 0 {
		return 0, io.EOF
	}
	select {
	case <-d.stop:
		return 0, io.ErrUnexpectedEOF
	case <-time.After(50 * time.Millisecond):
	}
	d.n--
	p[0] = 'P'
	return 1, nil
}

// A backup sent a byte now and then is dropped once an uploadIdle goes by with less than uploadMinRate a second
// (it held the one import slot, and the uploads' slots alike, for as long as it went on). One that can't get
// the slot soon is told to try again, as an upload is.
func TestImportBounded(t *testing.T) {
	defer func(i, w time.Duration) { uploadIdle, uploadWait = i, w }(uploadIdle, uploadWait)
	uploadIdle, uploadWait = 300*time.Millisecond, 100*time.Millisecond
	_, app, _ := newTestApp(t)
	send := func(body io.Reader) chan *httptest.ResponseRecorder {
		done := make(chan *httptest.ResponseRecorder, 1)
		go func() {
			r := httptest.NewRequest("POST", "/api/import", body)
			r.Header.Set("Content-Type", "application/zip")
			rec := httptest.NewRecorder()
			app.ServeHTTP(rec, r)
			done <- rec
		}()
		return done
	}
	stop := make(chan struct{})
	defer close(stop)
	select {
	case rec := <-send(&drip{n: 1000, stop: stop}): // 50 s
		if rec.Code != 400 {
			t.Errorf("trickled: %d %s", rec.Code, rec.Body)
		}
	case <-time.After(5 * time.Second):
		t.Error("a backup sent a byte at a time is still read")
	}

	importSem <- struct{}{}
	defer func() { <-importSem }()
	select {
	case rec := <-send(strings.NewReader("PK")):
		if rec.Code != 503 || !strings.Contains(rec.Body.String(), "もう一度") {
			t.Errorf("busy: %d %s", rec.Code, rec.Body)
		}
	case <-time.After(5 * time.Second):
		t.Error("an import waits for its turn without saying so")
	}
}

// cancelOn calls cancel once it has read mark.
type cancelOn struct {
	io.ReaderAt
	mark   string
	cancel func()
}

func (c cancelOn) ReadAt(p []byte, off int64) (int, error) {
	n, err := c.ReaderAt.ReadAt(p, off)
	if bytes.Contains(p[:n], []byte(c.mark)) {
		c.cancel()
	}
	return n, err
}

// An import whose client went away stops: the artifact being copied out isn't added, and none after it is tried.
// Those added before stay.
func TestImportStopsWhenClientGoes(t *testing.T) {
	ids := []string{badID, "aaaaaaaaaaaa", "ffffffffffff"}
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	for _, id := range ids {
		w, _ := z.Create(id + "/meta.json")
		io.WriteString(w, backupMeta(id, nil, "a.txt"))
		w, _ = z.CreateHeader(&zip.FileHeader{Name: id + "/v1/a.txt", Method: zip.Store})
		io.WriteString(w, "file of "+id)
	}
	w, _ := z.CreateHeader(&zip.FileHeader{Name: "pad", Method: zip.Store}) // past the zip's end that is read first
	w.Write(make([]byte, 70<<10))
	z.Close()
	a, _, _ := newTestApp(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	r := cancelOn{bytes.NewReader(buf.Bytes()), "file of " + ids[1], cancel}
	res, err := a.store.ImportContext(ctx, r, int64(buf.Len()), true)
	if !errors.Is(err, context.Canceled) || res == nil || !slices.Equal(res.Added, ids[:1]) || len(res.Failed) != 0 {
		t.Fatalf("%v %+v", err, res)
	}
	for _, id := range ids[1:] {
		if _, err := a.store.Get(id); err == nil {
			t.Errorf("%s was added", id)
		}
	}
	if left, _ := os.ReadDir(filepath.Join(a.store.dir, ".tmp")); len(left) != 0 {
		t.Errorf("left in .tmp: %v", left)
	}
}

// A client that goes away once an artifact is copied out, while it is synced, adds nothing: the import was
// told stopped, so nothing goes in after that.
func TestImportStopsBeforeItCommits(t *testing.T) {
	const id = "aaaaaaaaaaaa"
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	w, _ := z.Create(id + "/meta.json")
	io.WriteString(w, backupMeta(id, nil, "a.txt"))
	w, _ = z.Create(id + "/v1/a.txt")
	io.WriteString(w, "x")
	z.Close()
	a, _, _ := newTestApp(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	defer func(f func(*os.File) error) { fsync = f }(fsync)
	fsync = func(f *os.File) error { cancel(); return nil }
	if _, err := a.store.ImportContext(ctx, bytes.NewReader(buf.Bytes()), int64(buf.Len()), true); !errors.Is(err, context.Canceled) {
		t.Errorf("%v", err)
	}
	if _, err := a.store.Get(id); err == nil {
		t.Error("added after the client left")
	}
}

// cancelAtEOF calls cancel once r is read to its end: a client that sent all of a backup, then went away.
type cancelAtEOF struct {
	r      io.Reader
	cancel func()
}

func (c cancelAtEOF) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	if err == io.EOF {
		c.cancel()
	}
	return n, err
}

// POST /api/import stops once its client goes away after sending the zip: nothing more is added.
func TestImportHTTPStopsWhenClientGoes(t *testing.T) {
	a, app, _ := newTestApp(t)
	z := buildZip(map[string]string{badID + "/meta.json": backupMeta(badID, nil, "a.txt"), badID + "/v1/a.txt": "x",
		"ffffffffffff/meta.json": backupMeta("ffffffffffff", nil, "a.txt"), "ffffffffffff/v1/a.txt": "x"})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	r := httptest.NewRequest("POST", "/api/import", cancelAtEOF{bytes.NewReader(z), cancel}).WithContext(ctx)
	r.Header.Set("Content-Type", "application/zip")
	app.ServeHTTP(httptest.NewRecorder(), r)
	if l, _ := a.store.List("", "", ""); len(l) != 0 {
		t.Errorf("%d added after the client went away", len(l))
	}
}

// What publishing and editing allow is what a backup restores: the same limits on both sides.
func TestPublishedCanBeRestored(t *testing.T) {
	a, _, _ := newTestApp(t)
	put := func(in *Meta, files ...string) (*Meta, error) {
		return a.store.Publish(in, func(put func(string, io.Reader) error) error {
			for _, f := range files {
				if err := put(f, strings.NewReader("x")); err != nil {
					return err
				}
			}
			return nil
		})
	}
	long := strings.Repeat("あ", metaMaxText/3+1)
	if _, err := put(&Meta{Title: "t", Description: long}, "a.html"); err == nil {
		t.Error("published a description import refuses")
	}
	m, err := put(&Meta{Title: "  spaced  ", Tags: []string{" a ", "a", ""}, Description: strings.Repeat("あ", metaMaxText/3-100)}, "a.html")
	if err != nil {
		t.Fatal(err)
	}
	if m.Title != "spaced" || len(m.Tags) != 1 || m.Tags[0] != "a" {
		t.Errorf("not tidied as an edit would: %q %q", m.Title, m.Tags)
	}
	if _, err := a.store.Edit(m.ID, device{}, nil, &long, nil, nil); err == nil {
		t.Error("edited to a description import refuses")
	}
	// One file typed in two Unicode forms is one file on this disk
	if _, err := put(&Meta{Title: "t"}, "café.html", "café.html"); err == nil {
		t.Error("café twice")
	}
	var buf bytes.Buffer
	if _, err := a.store.Export(&buf); err != nil {
		t.Fatal(err)
	}
	b, _, _ := newTestApp(t)
	res, err := b.store.Import(bytes.NewReader(buf.Bytes()), int64(buf.Len()), true)
	if err != nil || len(res.Added) != 1 || len(res.Failed) != 0 {
		t.Errorf("restore: %v %+v", err, res)
	}
}

// artitail -import: a backup from a file on this Mac
func TestImportFrom(t *testing.T) {
	a, _, _ := newTestApp(t)
	a.store.Publish(&Meta{Title: "t"}, func(put func(string, io.Reader) error) error { return put("a.html", strings.NewReader("x")) })
	zipFile := filepath.Join(t.TempDir(), "b.zip")
	if err := exportTo(a.store, zipFile); err != nil {
		t.Fatal(err)
	}
	b, _, _ := newTestApp(t)
	if err := importFrom(b.store, zipFile); err != nil {
		t.Fatal(err)
	}
	if l, _ := b.store.List("", "", ""); len(l) != 1 {
		t.Errorf("%d restored", len(l))
	}
}

// One version as a zip of plain files, in a folder named after the title.
func TestZipVersion(t *testing.T) {
	a, app, files := newTestApp(t)
	body, ct := multipartBody(t, map[string]string{"title": ` a/b:"c"` + "\n"}, map[string]string{"index.html": "<p>1", "img/x.png": "png"})
	m := publishOK(t, app, body, ct)
	body, ct = multipartBody(t, map[string]string{"id": m.ID}, map[string]string{"index.html": "<p>2"})
	publishOK(t, app, body, ct)

	rec := do(app, "GET", "/api/artifacts/"+m.ID+"/versions/1/zip", "", "Sec-Fetch-Site", "same-origin")
	if rec.Code != 200 || rec.Header().Get("Content-Disposition") != "attachment" || rec.Header().Get("Content-Type") != "application/zip" {
		t.Fatalf("zip: %d %v", rec.Code, rec.Header())
	}
	z, err := zip.NewReader(bytes.NewReader(rec.Body.Bytes()), int64(rec.Body.Len()))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, f := range z.File {
		names = append(names, f.Name)
	}
	slices.Sort(names)
	if want := []string{"a-b--c-/img/x.png", "a-b--c-/index.html"}; !slices.Equal(names, want) {
		t.Fatalf("names %q, want %q", names, want)
	}
	for _, f := range z.File { // v1's files, not the latest
		if strings.HasSuffix(f.Name, "index.html") {
			r, _ := f.Open()
			if b, _ := io.ReadAll(r); string(b) != "<p>1" {
				t.Errorf("index.html = %q", b)
			}
		}
	}
	for u, want := range map[string]int{"/versions/9/zip": 404, "/versions/0/zip": 404, "/versions/x/zip": 404} {
		if rec := do(app, "GET", "/api/artifacts/"+m.ID+u, ""); rec.Code != want {
			t.Errorf("%s: %d", u, rec.Code)
		}
	}
	if rec := do(app, "GET", "/api/artifacts/"+m.ID+"/versions/1/zip", "", "Sec-Fetch-Site", "cross-site"); rec.Code != 403 {
		t.Errorf("cross-site: %d", rec.Code)
	}

	// A file gone midway: the connection is cut, not a zip that looks complete
	os.Remove(filepath.Join(a.store.dir, m.ID, "v1", "index.html"))
	srv := httptest.NewServer(app)
	defer srv.Close()
	r, _ := http.NewRequest("GET", srv.URL+"/api/artifacts/"+m.ID+"/versions/1/zip", nil)
	r.Host = "example.com"
	if res, err := http.DefaultClient.Do(r); err == nil {
		if _, rerr := io.ReadAll(res.Body); rerr == nil { // a browser would call that download finished
			t.Error("a broken version's zip ended as if complete")
		}
	}

	// ?download on the files origin: saved as the file it is, never rendered, no name in the header
	rec = do(files, "GET", "/"+m.ID+"/v1/img/x.png?download", "")
	if rec.Header().Get("Content-Disposition") != "attachment" || rec.Body.String() != "png" {
		t.Errorf("download: %v %q", rec.Header(), rec.Body)
	}
}

func TestFolderName(t *testing.T) {
	for in, want := range map[string]string{"": "id", " .. ": "id", "日本語 の題": "日本語 の題", "a/b\\c": "a-b-c", strings.Repeat("あ", 100): strings.Repeat("あ", 80)} {
		if got := folderName(in, "id"); got != want {
			t.Errorf("folderName(%q) = %q, want %q", in, got, want)
		}
	}
}

// A backup restored after the artifact was deleted never hands out a number it used since: files are cached
// as immutable by number, so a reused v3 would show the deleted v3.
func TestRestoreAfterDeleteKeepsNumbersUsed(t *testing.T) {
	a, app, files := newTestApp(t)
	m := publish(t, app, "", map[string]string{"index.html": "one"})
	publish(t, app, m.ID, map[string]string{"index.html": "two"})
	var zipped bytes.Buffer
	if _, err := a.store.Export(&zipped); err != nil {
		t.Fatal(err)
	}
	publish(t, app, m.ID, map[string]string{"index.html": "three"})
	if err := a.store.Delete(m.ID, 3); err != nil {
		t.Fatal(err)
	}
	if res, err := a.store.Import(bytes.NewReader(zipped.Bytes()), int64(zipped.Len()), true); err != nil || len(res.Added) != 1 {
		t.Fatalf("import: %v %+v", err, res)
	}
	if v := publish(t, app, m.ID, map[string]string{"index.html": "four"}).Version; v != 4 {
		t.Fatalf("published as v%d after the restore", v)
	}
	if rec := do(files, "GET", "/"+m.ID+"/v3/index.html", ""); rec.Code != 404 {
		t.Errorf("v3 serves %q", rec.Body)
	}
}

// A meta just under the limit (compact, as checkMeta measures it) is restored: from a backup made now, and
// from an older one whose meta.json is indented, which makes it larger than the limit.
func TestBackupNearMetaLimit(t *testing.T) {
	defer func(m int) { metaMax = m }(metaMax)
	metaMax = 4096
	a, _, _ := newTestApp(t)
	m, err := a.store.Publish(&Meta{Title: "t"}, func(put func(string, io.Reader) error) error {
		for i := range 120 {
			if err := put(fmt.Sprintf("f%03d.txt", i), strings.NewReader("x")); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	compact, _ := json.Marshal(m)
	indented, _ := json.MarshalIndent(m, "", "  ")
	if len(compact) > metaMax || len(indented) <= metaMax {
		t.Fatalf("not near the limit: %d compact, %d indented", len(compact), len(indented))
	}
	var zipped bytes.Buffer
	if _, err := a.store.Export(&zipped); err != nil {
		t.Fatal(err)
	}
	old := map[string]string{m.ID + "/meta.json": string(indented)}
	for _, f := range m.Files {
		old[m.ID+"/v1/"+f] = "x"
	}
	for name, z := range map[string][]byte{"made now": zipped.Bytes(), "indented": buildZip(old)} {
		b, _, _ := newTestApp(t)
		if res, err := b.store.Import(bytes.NewReader(z), int64(len(z)), true); err != nil || len(res.Added) != 1 {
			t.Errorf("%s: %v %+v", name, err, res)
		}
	}
}

// A restored comment is never addressed by a version that isn't there: it moves to the next one, or opens again.
func TestRestoredCommentsNameVersionsThatExist(t *testing.T) {
	// A backup made before export reconciled them: done in v2 and v4, of which only v1 and v3 are in it
	z := buildZip(map[string]string{
		badID + "/meta.json": backupMeta(badID, func(m *Meta) {
			m.Version, m.LastVersion = 3, 4
			m.Versions = []VersionInfo{{Version: 1, Entry: "a.html", Files: []string{"a.html"}}, {Version: 3, Entry: "a.html", Files: []string{"a.html"}}}
			m.Comments = []Comment{{ID: "0000000a", Version: 1, Text: "x", DoneIn: 2}, {ID: "0000000b", Version: 1, Text: "y", DoneIn: 4}}
		}, "a.html"),
		badID + "/v1/a.html": "1", badID + "/v3/a.html": "3",
	})
	a, app, _ := newTestApp(t)
	if res, err := a.store.Import(bytes.NewReader(z), int64(len(z)), true); err != nil || len(res.Added) != 1 {
		t.Fatalf("import: %v %+v", err, res)
	}
	if m, _ := a.store.Get(badID); m.Comments[0].DoneIn != 3 || m.Comments[1].DoneIn != 0 {
		t.Errorf("restored: %+v", m.Comments)
	}

	// Export leaves out a version whose files are gone: what it addressed isn't addressed in the backup
	m := publish(t, app, "", map[string]string{"a.html": "1"})
	publish(t, app, m.ID, map[string]string{"a.html": "2"})
	c, _ := a.store.AddComment(m.ID, 1, nil, "fix", "me")
	a.store.SetCommentDone(m.ID, c.Comments[0].ID, true)
	os.RemoveAll(filepath.Join(a.store.dir, m.ID, "v2"))
	var buf bytes.Buffer
	a.store.Export(&buf)
	zr, _ := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	var out Meta
	for _, f := range zr.File {
		if f.Name == m.ID+"/meta.json" {
			readJSON(f, &out)
		}
	}
	if len(out.Comments) != 1 || out.Comments[0].DoneIn != 0 {
		t.Errorf("exported: %+v", out.Comments)
	}
}

// What can't be read (not deleted meanwhile) fails the backup and is named, instead of a download that looks
// complete; artitail -import fails when an artifact wasn't added.
func TestBackupSaysWhatItLacks(t *testing.T) {
	a, app, _ := newTestApp(t)
	bad := publish(t, app, "", map[string]string{"a.html": "x"})
	os.WriteFile(filepath.Join(a.store.dir, bad.ID, "meta.json"), []byte("{"), 0o644)
	locked := publish(t, app, "", map[string]string{"a.html": "x"})
	publish(t, app, locked.ID, map[string]string{"a.html": "y"})
	f := filepath.Join(a.store.dir, locked.ID, "v1", "a.html")
	os.Chmod(f, 0)
	defer os.Chmod(f, 0o644)
	for _, method := range []string{"POST", "GET"} {
		rec := do(app, method, "/api/export", "", "Sec-Fetch-Site", "same-origin")
		if rec.Code != 500 || !strings.Contains(rec.Body.String(), bad.ID) || !strings.Contains(rec.Body.String(), locked.ID+" v1") ||
			strings.Contains(rec.Body.String(), a.store.dir) || rec.Header().Get("Content-Disposition") != "" {
			t.Errorf("export (%s): %d %v %s", method, rec.Code, rec.Header(), rec.Body)
		}
	}
	if left, _ := os.ReadDir(filepath.Join(a.store.dir, ".tmp")); len(left) != 0 {
		t.Errorf("left in .tmp: %v", left)
	}
	if err := exportTo(a.store, filepath.Join(t.TempDir(), "b.zip")); err == nil {
		t.Error("artitail -export succeeded")
	}

	zipFile := filepath.Join(t.TempDir(), "bad.zip")
	os.WriteFile(zipFile, buildZip(map[string]string{badID + "/meta.json": backupMeta(badID, nil, "index.html")}), 0o644)
	if err := importFrom(a.store, zipFile); err == nil {
		t.Error("artitail -import succeeded with an artifact left out")
	}
}

type readCount struct {
	io.ReaderAt
	n int64
}

func (r *readCount) ReadAt(p []byte, off int64) (int, error) {
	n, err := r.ReaderAt.ReadAt(p, off)
	r.n += int64(n)
	return n, err
}

// artitail -export makes its file only once it's whole, so one cut short (^C, a crash) leaves no zip that looks
// done, nor one that stops the next run. Never over another file. (A FIFO among the files holds the export.)
func TestExportFileAppearsWhole(t *testing.T) {
	a, app, _ := newTestApp(t)
	m := publish(t, app, "", map[string]string{"a.txt": "x"})
	fifo := filepath.Join(a.store.dir, m.ID, "v1", "a.txt")
	os.Remove(fifo)
	if err := syscall.Mkfifo(fifo, 0o600); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	name := filepath.Join(dir, "b.zip")
	done := make(chan error, 1)
	go func() { done <- exportTo(a.store, name) }()
	for start := time.Now(); ; time.Sleep(10 * time.Millisecond) {
		if ents, _ := os.ReadDir(dir); len(ents) > 0 || time.Since(start) > 5*time.Second {
			break
		}
	}
	if _, err := os.Stat(name); err == nil {
		t.Error("the backup is there before it's whole")
	}
	w, err := os.OpenFile(fifo, os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	io.WriteString(w, "x")
	w.Close()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if ents, _ := os.ReadDir(dir); len(ents) != 1 {
		t.Errorf("left: %v", ents)
	}
	if z, err := zip.OpenReader(name); err != nil || len(z.File) != 2 {
		t.Errorf("the backup: %v", err)
	} else {
		z.Close()
	}
	if err := exportTo(a.store, name); !errors.Is(err, fs.ErrExist) {
		t.Errorf("over another file: %v", err)
	}
}

// A zip with too many entries is refused before its whole directory is read (and held in memory); one with
// more than a 16-bit count (zip64) still goes in.
func TestImportCapsEntriesFirst(t *testing.T) {
	entries := map[string]string{badID + "/meta.json": backupMeta(badID, nil, "index.html"), badID + "/v1/index.html": "x"}
	for i := range 70_000 {
		entries[fmt.Sprintf("junk/%d", i)] = ""
	}
	z := buildZip(entries)
	a, _, _ := newTestApp(t)
	if res, err := a.store.Import(bytes.NewReader(z), int64(len(z)), true); err != nil || len(res.Added) != 1 {
		t.Fatalf("70,000 entries: %v %+v", err, res)
	}

	defer func(n int) { importMaxEntries = n }(importMaxEntries)
	importMaxEntries = 10
	r := &readCount{ReaderAt: bytes.NewReader(z)}
	b, _, _ := newTestApp(t)
	if _, err := b.store.Import(r, int64(len(z)), true); !errors.Is(err, errBadBackup) || r.n > 256<<10 {
		t.Errorf("read %d bytes of a %d-byte zip: %v", r.n, len(z), err)
	}
}

// A zip whose headers have the longest names, extra fields and comments (archive/zip keeps all three) is refused
// before it reads more than importMaxDir of them: 393 MB of them took 640 MB.
func TestImportCapsDirectoryBytes(t *testing.T) {
	const n, l = 20, 0xffff
	le := binary.LittleEndian
	var z []byte
	for range n {
		h := append([]byte("PK\x01\x02"), make([]byte, 42)...)
		le.PutUint16(h[28:], l) // name, extra, comment
		le.PutUint16(h[30:], l)
		le.PutUint16(h[32:], l)
		extra := append([]byte{0xfe, 0xca, 0xfb, 0xff}, make([]byte, l-4)...)
		z = slices.Concat(z, h, bytes.Repeat([]byte("a"), l), extra, bytes.Repeat([]byte("c"), l))
	}
	end := append([]byte("PK\x05\x06"), make([]byte, 18)...)
	le.PutUint16(end[8:], n)
	le.PutUint16(end[10:], n)
	le.PutUint32(end[12:], uint32(len(z)))
	z = append(z, end...)

	defer func(n int64) { importMaxDir = n }(importMaxDir)
	importMaxDir = 1 << 20
	a, _, _ := newTestApp(t)
	r := &readCount{ReaderAt: bytes.NewReader(z)}
	if _, err := a.store.Import(r, int64(len(z)), true); !errors.Is(err, errDirTooLarge) || r.n > 2<<20 {
		t.Errorf("read %d bytes of a %d-byte zip: %v", r.n, len(z), err)
	}
}

// tailReader is a file of size bytes: zeros, then tail.
type tailReader struct {
	size int64
	tail []byte
}

func (r tailReader) ReadAt(p []byte, off int64) (int, error) {
	start := r.size - int64(len(r.tail))
	for i := range p {
		if o := off + int64(i); o >= start && o < r.size {
			p[i] = r.tail[o-start]
		} else {
			p[i] = 0
		}
	}
	if off+int64(len(p)) > r.size {
		return int(max(r.size-off, 0)), io.EOF
	}
	return len(p), nil
}

// A zip64 end record declaring more files than the limit is refused before archive/zip makes room for them all
// (8 bytes each, up to the zip's size / 30, before it reads one header).
func TestImportRefusesDeclaredCountFirst(t *testing.T) {
	const size, declared = 8 << 30, 100_000_000
	le := binary.LittleEndian
	p := uint64(size - 98) // where the zip64 end record is: then its locator, then the end record
	end64 := append([]byte("PK\x06\x06"), make([]byte, 52)...)
	le.PutUint64(end64[4:], 44)
	le.PutUint64(end64[24:], declared)
	le.PutUint64(end64[32:], declared)
	le.PutUint64(end64[48:], p) // the directory "starts" there: inside the file
	loc := append([]byte("PK\x06\x07"), make([]byte, 16)...)
	le.PutUint64(loc[8:], p)
	le.PutUint32(loc[16:], 1)
	end := append([]byte("PK\x05\x06"), make([]byte, 18)...)
	le.PutUint16(end[8:], 0xffff)
	le.PutUint16(end[10:], 0xffff)
	le.PutUint32(end[12:], 0xffffffff)
	le.PutUint32(end[16:], 0xffffffff)
	r := tailReader{size, slices.Concat(end64, loc, end)}

	a, _, _ := newTestApp(t)
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	_, err := a.store.Import(r, size, true)
	runtime.ReadMemStats(&after)
	if !errors.Is(err, errTooManyFiles) || after.TotalAlloc-before.TotalAlloc > 64<<20 {
		t.Errorf("%v, after allocating %d MB", err, (after.TotalAlloc-before.TotalAlloc)>>20)
	}
}

// The page's export is made once: POST makes it and answers where to save it from, and that GET sends what was
// made (asked for again too, until it expires) instead of making another. A new one replaces it. Not made when
// the disk can't hold it.
func TestExportMadeOnce(t *testing.T) {
	defer func(d time.Duration, s, m int64) { exportKeep, diskSpare, mcpSpare = d, s, m }(exportKeep, diskSpare, mcpSpare)
	logs := captureLog(t)
	a, app, _ := newTestApp(t)
	first := publish(t, app, "", map[string]string{"a.html": "1"})
	export := func() string {
		t.Helper()
		rec := do(app, "POST", "/api/export", "", "Sec-Fetch-Site", "same-origin")
		var out struct{ URL string }
		if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &out) != nil || !strings.HasPrefix(out.URL, "/api/export?t=") {
			t.Fatalf("POST: %d %s", rec.Code, rec.Body)
		}
		return out.URL
	}
	exports := func() int { m, _ := filepath.Glob(filepath.Join(a.store.dir, ".tmp", "export-*")); return len(m) }
	u := export()
	publish(t, app, "", map[string]string{"b.html": "2"}) // after it was made
	for range 2 {
		rec := do(app, "GET", u, "", "Sec-Fetch-Site", "none")
		z, err := zip.NewReader(bytes.NewReader(rec.Body.Bytes()), int64(rec.Body.Len()))
		if rec.Code != 200 || err != nil || len(z.File) != 2 || z.File[0].Name != first.ID+"/v1/a.html" ||
			!strings.HasPrefix(rec.Header().Get("Content-Disposition"), "attachment") {
			t.Fatalf("GET: %d %v %s", rec.Code, err, rec.Body.String()[:min(rec.Body.Len(), 200)])
		}
	}
	if n := strings.Count(logs.String(), "exported a backup"); n != 1 {
		t.Errorf("made %d times", n)
	}

	u2 := export()
	if rec := do(app, "GET", u, ""); rec.Code != 404 || exports() != 1 {
		t.Errorf("the one it replaced: %d, %d in .tmp", rec.Code, exports())
	}
	exportKeep = 50 * time.Millisecond
	export()
	time.Sleep(300 * time.Millisecond)
	if rec := do(app, "GET", u2, ""); rec.Code != 404 || exports() != 0 {
		t.Errorf("expired: %d, %d in .tmp", rec.Code, exports())
	}

	diskSpare = 1 << 62 // what an upload must leave; a backup is gone within minutes, so it needs less
	export()
	time.Sleep(300 * time.Millisecond) // expired
	mcpSpare = 1 << 62
	if rec := do(app, "POST", "/api/export", "", "Sec-Fetch-Site", "same-origin"); rec.Code != 507 || !strings.Contains(rec.Body.String(), "空き") || exports() != 0 {
		t.Errorf("no room: %d %s", rec.Code, rec.Body)
	}
}

// Where a hard link can't be made (exFAT, FAT), the file is renamed instead, never over another. LINKNEW_DISK:
// a folder on such a disk (a mounted exFAT image, say) to try it on; else this one fails as there.
func TestLinkNewWithoutHardLinks(t *testing.T) {
	d := t.TempDir()
	if disk := os.Getenv("LINKNEW_DISK"); disk != "" {
		d, _ = os.MkdirTemp(disk, "linknew-")
		defer os.RemoveAll(d)
	} else {
		defer func(f func(string, string) error) { hardLink = f }(hardLink)
		hardLink = func(string, string) error { return syscall.ENOTSUP }
	}
	tmp, name, taken := filepath.Join(d, "x.part"), filepath.Join(d, "x"), filepath.Join(d, "taken")
	os.WriteFile(tmp, []byte("new"), 0o600)
	os.WriteFile(taken, []byte("older"), 0o600)
	if err := linkNew(tmp, taken); !errors.Is(err, fs.ErrExist) {
		t.Errorf("over another: %v", err)
	}
	if b, _ := os.ReadFile(taken); string(b) != "older" {
		t.Errorf("the other is now %q", b)
	}
	if err := linkNew(tmp, name); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(tmp); err == nil {
		t.Error("still under its temp name")
	}
	if b, _ := os.ReadFile(name); string(b) != "new" {
		t.Errorf("renamed: %q", b)
	}
}
