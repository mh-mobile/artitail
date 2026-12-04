package main

import (
	"bytes"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func newTestApp(t *testing.T) (*App, http.Handler, http.Handler) {
	s, err := NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	a := &App{store: s, appURL: "http://app", filesURL: "http://files"}
	return a, a.Handler(nil), a.FilesHandler()
}

func multipartBody(t *testing.T, fields map[string]string, files map[string]string) (*bytes.Buffer, string) {
	var b bytes.Buffer
	w := multipart.NewWriter(&b)
	for k, v := range fields {
		w.WriteField(k, v)
	}
	for name, content := range files {
		h := textproto.MIMEHeader{}
		h.Set("Content-Disposition", `form-data; name="file"; filename="`+name+`"`)
		p, _ := w.CreatePart(h)
		io.WriteString(p, content)
	}
	w.Close()
	return &b, w.FormDataContentType()
}

func post(h http.Handler, body io.Reader, ct string, hdr ...string) *httptest.ResponseRecorder {
	r := httptest.NewRequest("POST", "/api/artifacts", body)
	r.Header.Set("Content-Type", ct)
	for i := 0; i+1 < len(hdr); i += 2 {
		r.Header.Set(hdr[i], hdr[i+1])
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, r)
	return rec
}

func TestPublishServeAndVersion(t *testing.T) {
	_, app, files := newTestApp(t)
	body, ct := multipartBody(t, map[string]string{"title": "Demo", "tags": "a, b"},
		map[string]string{"index.html": "<h1>hi</h1>", "assets/x.js": "0123456789"})
	rec := post(app, body, ct)
	if rec.Code != 200 {
		t.Fatalf("publish: %d %s", rec.Code, rec.Body)
	}
	var out struct{ Artifact Meta }
	json.Unmarshal(rec.Body.Bytes(), &out)
	m := out.Artifact
	if m.Entry != "index.html" || m.Version != 1 || len(m.Tags) != 2 || len(m.Files) != 2 {
		t.Fatalf("meta: %+v", m)
	}

	// Nested path kept; HTML gets sandbox CSP; Range works (AVPlayer seeking).
	r := httptest.NewRequest("GET", "/"+m.ID+"/v1/assets/x.js", nil)
	r.Header.Set("Range", "bytes=2-4")
	rr := httptest.NewRecorder()
	files.ServeHTTP(rr, r)
	if rr.Code != 206 || rr.Body.String() != "234" {
		t.Fatalf("range: %d %q", rr.Code, rr.Body)
	}
	rr = httptest.NewRecorder()
	files.ServeHTTP(rr, httptest.NewRequest("GET", "/"+m.ID+"/latest/index.html", nil))
	if !strings.HasPrefix(rr.Header().Get("Content-Security-Policy"), "sandbox") {
		t.Fatalf("html must be sandboxed: %v", rr.Header())
	}

	// New version replaces the file set; history keeps each version's own entry.
	body, ct = multipartBody(t, map[string]string{"id": m.ID}, map[string]string{"clip.mp4": "v2"})
	if rec = post(app, body, ct); rec.Code != 200 {
		t.Fatalf("v2: %d %s", rec.Code, rec.Body)
	}
	json.Unmarshal(rec.Body.Bytes(), &out)
	v1, ok1 := out.Artifact.At(1)
	v2, ok2 := out.Artifact.At(0)
	if out.Artifact.Version != 2 || !ok1 || !ok2 || v1.Entry != "index.html" || len(v1.Files) != 2 || v2.Entry != "clip.mp4" || v2.Version != 2 {
		t.Fatalf("history: %+v", out.Artifact.Versions)
	}
	rr = httptest.NewRecorder()
	files.ServeHTTP(rr, httptest.NewRequest("GET", "/"+m.ID+"/v1", nil))
	if loc := rr.Header().Get("Location"); loc != "/"+m.ID+"/v1/index.html" {
		t.Fatalf("v1 redirect: %q", loc)
	}

	// Delete removes it; cross-origin delete is refused.
	del := func(origin string) int {
		r := httptest.NewRequest("DELETE", "/api/artifacts/"+m.ID, nil)
		if origin != "" {
			r.Header.Set("Origin", origin)
		}
		rec := httptest.NewRecorder()
		app.ServeHTTP(rec, r)
		return rec.Code
	}
	if c := del("http://files"); c != 403 {
		t.Fatalf("cross-origin delete: %d", c)
	}
	if c := del("http://app"); c != 204 {
		t.Fatalf("delete: %d", c)
	}
	rr = httptest.NewRecorder()
	files.ServeHTTP(rr, httptest.NewRequest("GET", "/"+m.ID+"/v1/index.html", nil))
	if rr.Code != 404 || del("") != 404 {
		t.Fatalf("still there after delete: %d", rr.Code)
	}
}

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
	} {
		if got := pickEntry("", files); got != want {
			t.Errorf("pickEntry(%v) = %q, want %q", files, got, want)
		}
	}
}

func TestVideoThumb(t *testing.T) {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg not installed")
	}
	clip := filepath.Join(t.TempDir(), "x.mp4")
	if b, err := exec.Command(ffmpeg, "-loglevel", "error", "-f", "lavfi", "-i", "color=c=red:s=64x36:d=1", "-pix_fmt", "yuv420p", clip).CombinedOutput(); err != nil {
		t.Fatalf("fixture: %v %s", err, b)
	}
	data, _ := os.ReadFile(clip)
	a, app, _ := newTestApp(t)
	publish := func(name, content string) string {
		body, ct := multipartBody(t, nil, map[string]string{name: content})
		rec := post(app, body, ct)
		var out struct{ Artifact Meta }
		json.Unmarshal(rec.Body.Bytes(), &out)
		return out.Artifact.ID
	}
	get := func(url string) *httptest.ResponseRecorder {
		rr := httptest.NewRecorder()
		app.ServeHTTP(rr, httptest.NewRequest("GET", url, nil))
		return rr
	}
	id := publish("clip.mp4", string(data))
	rr := get("/api/artifacts/" + id + "/thumb?v=1")
	if rr.Code != 200 || rr.Header().Get("Content-Type") != "image/jpeg" || !strings.Contains(rr.Header().Get("Cache-Control"), "immutable") {
		t.Fatalf("thumb: %d %v %s", rr.Code, rr.Header(), rr.Body)
	}
	st1, _ := os.Stat(filepath.Join(a.store.dir, id, "thumb-v1.jpg"))
	get("/api/artifacts/" + id + "/thumb?v=1")
	st2, _ := os.Stat(filepath.Join(a.store.dir, id, "thumb-v1.jpg"))
	if st1 == nil || !st1.ModTime().Equal(st2.ModTime()) {
		t.Fatal("thumb regenerated instead of reused")
	}
	for _, url := range []string{"/api/artifacts/" + id + "/thumb", "/api/artifacts/" + id + "/thumb?v=2", "/api/artifacts/" + publish("index.html", "x") + "/thumb?v=1"} {
		if rr := get(url); rr.Code != 404 || rr.Header().Get("Cache-Control") != "no-store" {
			t.Errorf("%s: %d %q", url, rr.Code, rr.Header().Get("Cache-Control"))
		}
	}
}

func TestReviewRegressions(t *testing.T) {
	a, app, files := newTestApp(t)
	pub := func(fields map[string]string, fs map[string]string) Meta {
		body, ct := multipartBody(t, fields, fs)
		rec := post(app, body, ct)
		if rec.Code != 200 {
			t.Fatalf("publish: %d %s", rec.Code, rec.Body)
		}
		var out struct{ Artifact Meta }
		json.Unmarshal(rec.Body.Bytes(), &out)
		return out.Artifact
	}
	m := pub(nil, map[string]string{"index.html": "x", "a.xml": "<x/>", "b.xhtml": "<x/>", "my file#1.html": "y"})

	// Orphan v2 (crash between rename and meta write) must not block the next publish.
	os.MkdirAll(filepath.Join(a.store.dir, m.ID, "v2"), 0o755)
	os.WriteFile(filepath.Join(a.store.dir, m.ID, "v2", "junk"), []byte("x"), 0o644)
	if m2 := pub(map[string]string{"id": m.ID}, map[string]string{"index.html": "v2"}); m2.Version != 2 || len(m2.Files) != 1 {
		t.Fatalf("publish over orphan: %+v", m2)
	}

	// XML-family documents can script too: they must be sandboxed. PDFs must not (breaks the viewer).
	for _, f := range []string{"a.xml", "b.xhtml"} {
		rr := httptest.NewRecorder()
		files.ServeHTTP(rr, httptest.NewRequest("GET", "/"+m.ID+"/v1/"+f, nil))
		if !strings.HasPrefix(rr.Header().Get("Content-Security-Policy"), "sandbox") {
			t.Errorf("%s not sandboxed: %v", f, rr.Header())
		}
	}

	// Names with URL-special characters are escaped.
	if got := a.VersionFileURL(m.ID, 1, "my file#1.html"); !strings.HasSuffix(got, "/v1/my%20file%231.html") {
		t.Errorf("unescaped URL: %s", got)
	}
}

func TestThumbFailureRemembered(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not installed")
	}
	a, app, _ := newTestApp(t)
	body, ct := multipartBody(t, nil, map[string]string{"broken.mp4": "not a video"})
	var out struct{ Artifact Meta }
	json.Unmarshal(post(app, body, ct).Body.Bytes(), &out)
	if _, err := a.store.Thumb(out.Artifact.ID, 1); err == nil {
		t.Fatal("thumb of a broken video succeeded")
	}
	if _, err := os.Stat(filepath.Join(a.store.dir, out.Artifact.ID, "thumb-v1.failed")); err != nil {
		t.Fatal("failure not remembered; every GET would rerun ffmpeg")
	}
}

func TestUINotCached(t *testing.T) {
	_, app, _ := newTestApp(t)
	rr := httptest.NewRecorder()
	app.ServeHTTP(rr, httptest.NewRequest("GET", "/", nil))
	if rr.Header().Get("Cache-Control") != "no-cache" {
		t.Fatalf("UI must revalidate: %v", rr.Header())
	}
}

func TestRejects(t *testing.T) {
	_, app, files := newTestApp(t)
	for _, name := range []string{"../evil.html", "/etc/passwd", "a/../../b", ".git/config"} {
		body, ct := multipartBody(t, nil, map[string]string{name: "x"})
		if rec := post(app, body, ct); rec.Code == 200 {
			t.Errorf("path %q accepted", name)
		}
	}
	body, ct := multipartBody(t, nil, map[string]string{"index.html": "x"})
	if rec := post(app, body, ct, "Origin", "http://files"); rec.Code != 403 {
		t.Errorf("cross-origin POST: %d", rec.Code)
	}
	rr := httptest.NewRecorder()
	files.ServeHTTP(rr, httptest.NewRequest("GET", "/.tmp/x", nil))
	if rr.Code != 404 {
		t.Errorf("tmp exposed: %d", rr.Code)
	}
}
