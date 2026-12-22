package server

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"artitail/internal/store"
)

func TestBackupRoundTrip(t *testing.T) {
	a, app, _ := newTestApp(t)
	var id string
	pub := func(fields, files map[string]string) {
		if id != "" {
			fields["id"] = id
		}
		body, ct := multipartBody(t, fields, files)
		var got struct{ Artifact store.Meta }
		json.Unmarshal(post(app, body, ct).Body.Bytes(), &got)
		id = got.Artifact.ID
	}
	pub(map[string]string{"title": "One", "tags": "x"}, map[string]string{"index.html": "v1", "assets/a.js": "js"})
	pub(map[string]string{}, map[string]string{"index.html": "v2"})
	pub(map[string]string{}, map[string]string{"index.html": "v3"})
	a.Store.DeleteVersion(id, 3) // numbers must stay unused after the trip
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
	b.Owner = theOwner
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
	m, err := b.Store.Get(first)
	if err != nil || m.Title != "One" || m.Version != 2 || m.LastVersion != 3 || len(m.Versions) != 2 || m.Tags[0] != "x" {
		t.Fatalf("imported meta: %+v %v", m, err)
	}
	rec = httptest.NewRecorder()
	files2.ServeHTTP(rec, httptest.NewRequest("GET", "/"+first+"/v1/assets/a.js", nil))
	if rec.Body.String() != "js" {
		t.Fatalf("imported file: %q", rec.Body)
	}
	if l, _ := b.Store.List("", "", ""); len(l) != 2 {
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

func backupMeta(id string, edit func(*store.Meta), files ...string) string {
	m := store.Meta{ID: id, Title: "T", Version: 1, Entry: files[0], Files: files,
		Versions: []store.VersionInfo{{Version: 1, Entry: files[0], Files: files}}}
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
			if _, err := a.Store.DeleteVersion(m.ID, 2); err != nil {
				t.Error(err)
			}
		}
		return buf.Write(p)
	})
	if n, err := a.Store.Export(deleting); err != nil || n != 1 {
		t.Fatalf("export: %d %v", n, err)
	}
	b, _, _ := newTestApp(t)
	b.Store.Import(bytes.NewReader(buf.Bytes()), int64(buf.Len()), true)
	if r, err := b.Store.Get(m.ID); err != nil || len(r.Versions) != 2 || r.Versions[0].Version != 1 || r.Versions[1].Version != 3 {
		t.Fatalf("restored: %+v %v", r, err)
	}

	os.RemoveAll(filepath.Join(a.Store.Dir(), m.ID, "v1")) // still listed
	if _, err := a.Store.Export(io.Discard); err == nil || !strings.Contains(err.Error(), m.ID+" v1") {
		t.Errorf("export without a listed version: %v", err)
	}
}

type writerFunc func([]byte) (int, error)

func (f writerFunc) Write(p []byte) (int, error) { return f(p) }

func TestBackupHTTPGuards(t *testing.T) {
	a, app, _ := newTestApp(t)
	a.Owner = theOwner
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
	a, app, _ := newTestApp(t)
	a.Owner = theOwner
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
		if rec.Code != 503 || !strings.Contains(rec.Body.String(), "ほかのバックアップを読み込んでいます") {
			t.Errorf("busy: %d %s", rec.Code, rec.Body)
		}
	case <-time.After(5 * time.Second):
		t.Error("an import waits for its turn without saying so")
	}
}

// A backup of no stated length is watched while it comes: once the disk would have less than DiskSpare left,
// it stops (507) and what came is gone.
func TestImportDiskFull(t *testing.T) {
	defer func(f func(string) (int64, bool)) { store.FreeSpace = f }(store.FreeSpace)
	a, app, _ := newTestApp(t)
	a.Owner = theOwner
	var sent atomic.Int64
	store.FreeSpace = func(string) (int64, bool) { return store.DiskSpare + 100<<20 - sent.Load(), true }
	r := httptest.NewRequest("POST", "/api/import", io.TeeReader(io.LimitReader(zeros{}, 1<<30), counter{&sent}))
	r.ContentLength = -1 // chunked: the first check takes it as 0 bytes
	r.Header.Set("Content-Type", "application/zip")
	rec := httptest.NewRecorder()
	app.ServeHTTP(rec, r)
	if rec.Code != 507 || sent.Load() > 200<<20 {
		t.Errorf("%d %s after %d MB", rec.Code, rec.Body, sent.Load()>>20)
	}
	if left, _ := os.ReadDir(filepath.Join(a.Store.Dir(), ".tmp")); len(left) != 0 {
		t.Errorf("left behind: %v", left)
	}
}

type zeros struct{}

func (zeros) Read(p []byte) (int, error) { clear(p); return len(p), nil }

type counter struct{ n *atomic.Int64 }

func (c counter) Write(p []byte) (int, error) { c.n.Add(int64(len(p))); return len(p), nil }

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
	a.Owner = theOwner
	z := buildZip(map[string]string{badID + "/meta.json": backupMeta(badID, nil, "a.txt"), badID + "/v1/a.txt": "x",
		"ffffffffffff/meta.json": backupMeta("ffffffffffff", nil, "a.txt"), "ffffffffffff/v1/a.txt": "x"})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	r := httptest.NewRequest("POST", "/api/import", cancelAtEOF{bytes.NewReader(z), cancel}).WithContext(ctx)
	r.Header.Set("Content-Type", "application/zip")
	app.ServeHTTP(httptest.NewRecorder(), r)
	if l, _ := a.Store.List("", "", ""); len(l) != 0 {
		t.Errorf("%d added after the client went away", len(l))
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
	os.Remove(filepath.Join(a.Store.Dir(), m.ID, "v1", "index.html"))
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

// A backup restored after the artifact was deleted never hands out a number it used since: files are cached
// as immutable by number, so a reused v3 would show the deleted v3.
func TestRestoreAfterDeleteKeepsNumbersUsed(t *testing.T) {
	a, app, files := newTestApp(t)
	m := publish(t, app, "", map[string]string{"index.html": "one"})
	publish(t, app, m.ID, map[string]string{"index.html": "two"})
	var zipped bytes.Buffer
	if _, err := a.Store.Export(&zipped); err != nil {
		t.Fatal(err)
	}
	publish(t, app, m.ID, map[string]string{"index.html": "three"})
	if err := a.Store.Delete(m.ID, 3); err != nil {
		t.Fatal(err)
	}
	if res, err := a.Store.Import(bytes.NewReader(zipped.Bytes()), int64(zipped.Len()), true); err != nil || len(res.Added) != 1 {
		t.Fatalf("import: %v %+v", err, res)
	}
	if v := publish(t, app, m.ID, map[string]string{"index.html": "four"}).Version; v != 4 {
		t.Fatalf("published as v%d after the restore", v)
	}
	if rec := do(files, "GET", "/"+m.ID+"/v3/index.html", ""); rec.Code != 404 {
		t.Errorf("v3 serves %q", rec.Body)
	}
}

// What can't be read (not deleted meanwhile) fails the backup and is named, instead of a download that looks
// complete; artitail -import fails when an artifact wasn't added.
func TestBackupSaysWhatItLacks(t *testing.T) {
	a, app, _ := newTestApp(t)
	bad := publish(t, app, "", map[string]string{"a.html": "x"})
	os.WriteFile(filepath.Join(a.Store.Dir(), bad.ID, "meta.json"), []byte("{"), 0o644)
	locked := publish(t, app, "", map[string]string{"a.html": "x"})
	publish(t, app, locked.ID, map[string]string{"a.html": "y"})
	f := filepath.Join(a.Store.Dir(), locked.ID, "v1", "a.html")
	os.Chmod(f, 0)
	defer os.Chmod(f, 0o644)
	for _, method := range []string{"POST", "GET"} {
		rec := do(app, method, "/api/export", "", "Sec-Fetch-Site", "same-origin")
		if rec.Code != 500 || !strings.Contains(rec.Body.String(), bad.ID) || !strings.Contains(rec.Body.String(), locked.ID+" v1") ||
			strings.Contains(rec.Body.String(), a.Store.Dir()) || rec.Header().Get("Content-Disposition") != "" {
			t.Errorf("export (%s): %d %v %s", method, rec.Code, rec.Header(), rec.Body)
		}
	}
	if left, _ := os.ReadDir(filepath.Join(a.Store.Dir(), ".tmp")); len(left) != 0 {
		t.Errorf("left in .tmp: %v", left)
	}
	if err := store.ExportTo(a.Store.Dir(), filepath.Join(t.TempDir(), "b.zip")); err == nil {
		t.Error("artitail -export succeeded")
	}

	zipFile := filepath.Join(t.TempDir(), "bad.zip")
	os.WriteFile(zipFile, buildZip(map[string]string{badID + "/meta.json": backupMeta(badID, nil, "index.html")}), 0o644)
	if err := store.ImportFrom(a.Store, zipFile); err == nil {
		t.Error("artitail -import succeeded with an artifact left out")
	}
}

// artitail -export makes its file only once it's whole, so one cut short (^C, a crash) leaves no zip that looks
// done, nor one that stops the next run. Never over another file. (A FIFO among the files holds the export.)
func TestExportFileAppearsWhole(t *testing.T) {
	a, app, _ := newTestApp(t)
	m := publish(t, app, "", map[string]string{"a.txt": "x"})
	fifo := filepath.Join(a.Store.Dir(), m.ID, "v1", "a.txt")
	os.Remove(fifo)
	if err := syscall.Mkfifo(fifo, 0o600); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	name := filepath.Join(dir, "b.zip")
	done := make(chan error, 1)
	go func() { done <- store.ExportTo(a.Store.Dir(), name) }()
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
	if err := store.ExportTo(a.Store.Dir(), name); !errors.Is(err, fs.ErrExist) {
		t.Errorf("over another file: %v", err)
	}
}

// The page's export is made once: POST makes it and answers where to save it from, and that GET sends what was
// made (asked for again too, until it expires) instead of making another. A new one replaces it. Not made when
// the disk can't hold it.
func TestExportMadeOnce(t *testing.T) {
	defer func(d time.Duration, s, m int64) { exportKeep, store.DiskSpare, mcpSpare = d, s, m }(exportKeep, store.DiskSpare, mcpSpare)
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
	exports := func() int { m, _ := filepath.Glob(filepath.Join(a.Store.Dir(), ".tmp", "export-*")); return len(m) }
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

	store.DiskSpare = 1 << 62 // what an upload must leave; a backup is gone within minutes, so it needs less
	export()
	time.Sleep(300 * time.Millisecond) // expired
	mcpSpare = 1 << 62
	if rec := do(app, "POST", "/api/export", "", "Sec-Fetch-Site", "same-origin"); rec.Code != 507 || !strings.Contains(rec.Body.String(), "空き") || exports() != 0 {
		t.Errorf("no room: %d %s", rec.Code, rec.Body)
	}
}
