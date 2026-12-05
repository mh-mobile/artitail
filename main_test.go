package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func newTestApp(t *testing.T) (*App, http.Handler, http.Handler) {
	s, err := NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	a := &App{store: s, appURL: "http://example.com", filesURL: "http://example.com:8081"}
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
	if c := del("http://example.com:8081"); c != 403 {
		t.Fatalf("cross-origin delete: %d", c)
	}
	if c := del("http://example.com"); c != 204 {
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
		"README.md":   {"shot.png", "README.md"},
		"demo.mp4":    {"README.md", "demo.mp4"},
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
	if _, err := a.store.Thumb(context.Background(), out.Artifact.ID, 1); err == nil {
		t.Fatal("thumb of a broken video succeeded")
	}
	if _, err := os.Stat(filepath.Join(a.store.dir, out.Artifact.ID, "thumb-v1.failed")); err != nil {
		t.Fatal("failure not remembered; every GET would rerun ffmpeg")
	}
}

func TestHostGuard(t *testing.T) {
	_, app, files := newTestApp(t) // app: example.com, files: example.com:8081
	for _, c := range []struct {
		h    http.Handler
		host string
		want int
	}{
		{app, "example.com", 200}, {app, "EXAMPLE.com:443", 200}, {app, "evil.test", 421},
		{files, "example.com:8081", 404}, {files, "evil.test", 421},
	} {
		r := httptest.NewRequest("GET", "/", nil)
		r.Host = c.host
		rr := httptest.NewRecorder()
		c.h.ServeHTTP(rr, r)
		if rr.Code != c.want {
			t.Errorf("host %q: %d, want %d", c.host, rr.Code, c.want)
		}
	}
}

func TestUICSPMatchesScript(t *testing.T) {
	if n := strings.Count(string(indexHTML), "<script"); n != 1 {
		t.Fatalf("CSP hashes exactly one inline script; found %d <script> tags", n)
	}
	_, app, _ := newTestApp(t)
	rr := httptest.NewRecorder()
	app.ServeHTTP(rr, httptest.NewRequest("GET", "/", nil))
	csp := rr.Header().Get("Content-Security-Policy")
	_, rest, _ := strings.Cut(string(indexHTML), "<script>")
	body, _, _ := strings.Cut(rest, "</script>")
	sum := sha256.Sum256([]byte(body))
	if !strings.Contains(csp, "'sha256-"+base64.StdEncoding.EncodeToString(sum[:])+"'") || !strings.Contains(csp, "frame-ancestors 'none'") {
		t.Fatalf("CSP doesn't pin the UI script: %s", csp)
	}
}

// Identity comes from the server (WhoIs), per request, and can't be forged by clients.
func TestCreatedByNotForgeable(t *testing.T) {
	a, _, _ := newTestApp(t)
	a.who = func(r *http.Request) string { return "node-" + r.Header.Get("X-Test-User") }
	srv := httptest.NewServer(nil)
	defer srv.Close()
	a.appURL = srv.URL
	srv.Config.Handler = a.Handler(a.MCPHandler())

	rpc := func(sid, user, body string) (*http.Response, string) {
		r, _ := http.NewRequest("POST", srv.URL+"/mcp", strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Accept", "application/json, text/event-stream")
		r.Header.Set("X-Test-User", user)
		r.Header.Set(whoHeader, "attacker") // forged
		if sid != "" {
			r.Header.Set("Mcp-Session-Id", sid)
		}
		res, err := http.DefaultClient.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(res.Body)
		res.Body.Close()
		return res, string(b)
	}
	res, _ := rpc("", "a", `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"t","version":"0"}}}`)
	sid := res.Header.Get("Mcp-Session-Id")
	rpc(sid, "a", `{"jsonrpc":"2.0","method":"notifications/initialized"}`)
	_, out := rpc(sid, "alice", `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"publish_artifact","arguments":{"title":"x","project":"","files":[{"path":"index.html","content":"1"}]}}}`)
	i := strings.Index(out, `\"id\":\"`)
	if i < 0 {
		t.Fatalf("publish: %s", out)
	}
	id := out[i+9 : i+21]
	rpc(sid, "bob", `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"publish_artifact","arguments":{"id":"`+id+`","project":"","files":[{"path":"index.html","content":"2"}]}}}`)
	m, err := a.store.Get(id)
	if err != nil {
		t.Fatal(err)
	}
	v1, _ := m.At(1)
	v2, _ := m.At(2)
	if v1.CreatedBy != "node-alice" || v2.CreatedBy != "node-bob" || m.CreatedBy != v2.CreatedBy {
		t.Fatalf("created_by: v1=%q v2=%q latest=%q", v1.CreatedBy, v2.CreatedBy, m.CreatedBy)
	}
	// update_artifact: tags replaced, title kept, no new version
	rpc(sid, "a", `{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"update_artifact","arguments":{"id":"`+id+`","tags":["p","q"]}}}`)
	if m, _ := a.store.Get(id); m.Title != "x" || strings.Join(m.Tags, ",") != "p,q" || m.Version != 2 {
		t.Fatalf("update_artifact: %+v", m)
	}

	// Multipart uploads can't set it either.
	body, ct := multipartBody(t, map[string]string{"created_by": "attacker"}, map[string]string{"index.html": "x"})
	r, _ := http.NewRequest("POST", srv.URL+"/api/artifacts", body)
	r.Header.Set("Content-Type", ct)
	r.Header.Set("X-Test-User", "carol")
	res, err = http.DefaultClient.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(res.Body)
	if !strings.Contains(string(b), `"created_by":"node-carol"`) {
		t.Fatalf("upload created_by: %s", b)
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
	if rec := post(app, body, ct, "Origin", "http://example.com:8081"); rec.Code != 403 {
		t.Errorf("cross-origin POST: %d", rec.Code)
	}
	rr := httptest.NewRecorder()
	files.ServeHTTP(rr, httptest.NewRequest("GET", "/.tmp/x", nil))
	if rr.Code != 404 {
		t.Errorf("tmp exposed: %d", rr.Code)
	}
}

// Round-3 review fixes.
func TestRound3Regressions(t *testing.T) {
	a, app, _ := newTestApp(t)

	// Case-only duplicates collide on macOS disks; reject instead of silently overwriting.
	body, ct := multipartBody(t, nil, map[string]string{"Index.html": "a", "index.html": "b"})
	if rr := post(app, body, ct); rr.Code == http.StatusOK || rr.Code == http.StatusCreated {
		t.Errorf("case-duplicate file names accepted: %d %s", rr.Code, rr.Body)
	}

	// Browsers hash the script after CRLF→LF, so a CRLF checkout must yield the same CSP.
	lf := a.uiCSP()
	orig := indexHTML
	indexHTML = []byte(strings.ReplaceAll(string(orig), "\n", "\r\n"))
	crlf := a.uiCSP()
	indexHTML = orig
	if lf != crlf {
		t.Error("CSP script hash changes with CRLF line endings")
	}

	// A thumbnail write must not land in a deleted artifact's directory.
	body, ct = multipartBody(t, nil, map[string]string{"x.html": "x"})
	var out struct{ Artifact Meta }
	json.Unmarshal(post(app, body, ct).Body.Bytes(), &out)
	id := out.Artifact.ID
	if err := a.store.Delete(id); err != nil {
		t.Fatal(err)
	}
	ran := false
	a.store.inArtifact(id, func() { ran = true })
	if ran {
		t.Error("wrote into a deleted artifact")
	}

	// A client that gave up must not wait for the ffmpeg slot.
	thumbSem <- struct{}{}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	done := make(chan struct{})
	go func() {
		body, ct := multipartBody(t, nil, map[string]string{"v.mp4": "x"})
		var o struct{ Artifact Meta }
		json.Unmarshal(post(app, body, ct).Body.Bytes(), &o)
		a.store.Thumb(ctx, o.Artifact.ID, 1)
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Error("canceled thumbnail request queued behind the ffmpeg slot")
	}
	<-thumbSem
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
	body, ct := multipartBody(t, nil, map[string]string{"x.html": "x"})
	var out struct{ Artifact Meta }
	json.Unmarshal(post(app, body, ct).Body.Bytes(), &out)
	if _, err := a.store.Get(strings.ToUpper(out.Artifact.ID)); err == nil {
		t.Error("uppercase id resolved to an artifact")
	}
}

func TestMarkdownRender(t *testing.T) {
	_, app, files := newTestApp(t)
	src := "# Title\n\n| a | b |\n|---|---|\n| 1 | 2 |\n\n- [x] done\n\n<script>alert(1)</script>\n\n<img src=x onerror=alert(1)>\n\n" +
		"[bad](javascript:alert(1)) [ext](https://example.org/) [sib](other.md#s) ![i](pic.png)\n"
	body, ct := multipartBody(t, nil, map[string]string{"notes.md": src, "x.html": "<script>1</script>"})
	var out struct{ Artifact Meta }
	json.Unmarshal(post(app, body, ct).Body.Bytes(), &out)
	id := out.Artifact.ID
	get := func(p string) *httptest.ResponseRecorder {
		rr := httptest.NewRecorder()
		req := httptest.NewRequest("GET", p, nil)
		req.Host = "example.com:8081"
		files.ServeHTTP(rr, req)
		return rr
	}

	rr := get("/" + id + "/v1/notes.md?render")
	h, csp := rr.Body.String(), rr.Header().Get("Content-Security-Policy")
	for _, want := range []string{"<h1>Title</h1>", "<table>", `type="checkbox"`, `href="https://example.org/" target="_blank"`, `href="other.md?render#s"`, `src="pic.png"`, `name="viewport"`} {
		if !strings.Contains(h, want) {
			t.Errorf("rendered page lacks %s", want)
		}
	}
	for _, bad := range []string{"<script", "onerror", "javascript:"} {
		if strings.Contains(h, bad) {
			t.Errorf("rendered page contains %s", bad)
		}
	}
	if !strings.HasPrefix(rr.Header().Get("Content-Type"), "text/html") || !strings.HasPrefix(csp, "sandbox ") ||
		strings.Contains(csp, "allow-scripts") || !strings.Contains(csp, "default-src 'none'") || !strings.Contains(csp, "img-src http://example.com:8081 ") {
		t.Errorf("headers: %s / %s", rr.Header().Get("Content-Type"), csp)
	}

	// Without ?render, or on other types, nothing changes.
	if rr := get("/" + id + "/v1/notes.md"); !strings.HasPrefix(rr.Header().Get("Content-Type"), "text/markdown") || !strings.Contains(rr.Body.String(), "<script>") {
		t.Errorf("raw .md changed: %s", rr.Header().Get("Content-Type"))
	}
	if rr := get("/" + id + "/v1/x.html?render"); rr.Body.String() != "<script>1</script>" || !strings.Contains(rr.Header().Get("Content-Security-Policy"), "allow-scripts") {
		t.Error("?render altered a non-markdown file")
	}
}

func TestMermaid(t *testing.T) {
	_, app, files := newTestApp(t)
	get := func(p string) *httptest.ResponseRecorder {
		rr := httptest.NewRecorder()
		req := httptest.NewRequest("GET", p, nil)
		req.Host = "example.com:8081"
		files.ServeHTTP(rr, req)
		return rr
	}
	body, ct := multipartBody(t, nil, map[string]string{
		"d.md":     "# D\n\n```mermaid\ngraph TD; A-->B\n```\n",
		"plain.md": "# P\n\n```go\nx := 1\n```\n\n`<code class=\"language-mermaid\">`\n",
	})
	var out struct{ Artifact Meta }
	json.Unmarshal(post(app, body, ct).Body.Bytes(), &out)
	id := out.Artifact.ID

	rr := get("/" + id + "/v1/d.md?render")
	csp := rr.Header().Get("Content-Security-Policy")
	if strings.Count(rr.Body.String(), "<script defer src=\"http://example.com:8081/_/") != 2 ||
		!strings.Contains(csp, "allow-scripts") || !strings.Contains(csp, "script-src http://example.com:8081/_/;") {
		t.Errorf("diagram page: %s\n%s", csp, rr.Body)
	}
	// No diagram (even if the text mentions the class): no scripts at all.
	rr = get("/" + id + "/v1/plain.md?render")
	if csp := rr.Header().Get("Content-Security-Policy"); strings.Contains(csp, "allow-scripts") || strings.Contains(csp, "script-src") || strings.Contains(rr.Body.String(), "<script") {
		t.Errorf("plain page got scripts: %s", csp)
	}
	// Rendered pages depend on the server version, so they must not be cached forever.
	if cc := rr.Header().Get("Cache-Control"); strings.Contains(cc, "immutable") {
		t.Errorf("rendered page cached as %q", cc)
	}

	rr = get("/_/" + mermaidJS)
	if rr.Code != 200 || rr.Header().Get("Content-Encoding") != "gzip" || !strings.HasPrefix(rr.Header().Get("Content-Type"), "text/javascript") ||
		!strings.Contains(rr.Header().Get("Cache-Control"), "immutable") || rr.Body.Len() < 1<<20 {
		t.Errorf("mermaid asset: %d %v len=%d", rr.Code, rr.Header(), rr.Body.Len())
	}
	if rr := get("/_/mermaid-init.js"); rr.Code != 200 || strings.Contains(rr.Header().Get("Cache-Control"), "immutable") {
		t.Errorf("init asset: %d %v", rr.Code, rr.Header())
	}
	if rr := get("/_/nope.js"); rr.Code != 404 {
		t.Errorf("unknown asset: %d", rr.Code)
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

func TestSourceView(t *testing.T) {
	_, app, files := newTestApp(t)
	body, ct := multipartBody(t, map[string]string{"title": "S"}, map[string]string{"index.html": "<script>alert(1)</script>", "x.bin": "a\x00b"})
	var got struct{ Artifact Meta }
	json.Unmarshal(post(app, body, ct).Body.Bytes(), &got)
	get := func(name string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		files.ServeHTTP(rec, httptest.NewRequest("GET", "/"+got.Artifact.ID+"/v1/"+name+"?source", nil))
		return rec
	}
	rec := get("index.html")
	if rec.Code != 200 || strings.Contains(rec.Body.String(), "<script>") || !strings.Contains(rec.Body.String(), "&lt;script&gt;alert(1)") {
		t.Fatalf("source not escaped: %d %s", rec.Code, rec.Body)
	}
	if csp := rec.Header().Get("Content-Security-Policy"); !strings.HasPrefix(csp, "sandbox;") || !strings.Contains(csp, "default-src 'none'") {
		t.Fatalf("csp: %q", csp)
	}
	if rec := get("x.bin"); rec.Code != 415 {
		t.Fatalf("binary: %d", rec.Code)
	}
}

// A Markdown file that takes too long to render is shown as source, at once from then on; others still render.
func TestMarkdownTooSlow(t *testing.T) {
	_, app, files := newTestApp(t)
	defer func(w time.Duration) { mdWait = w }(mdWait)
	mdWait = 100 * time.Millisecond
	body, ct := multipartBody(t, nil, map[string]string{"ok.md": "# Fine", "slow.md": strings.Repeat("[a](", 12_000)})
	var out struct{ Artifact Meta }
	json.Unmarshal(post(app, body, ct).Body.Bytes(), &out)
	get := func(p string) (string, time.Duration) {
		rr, req := httptest.NewRecorder(), httptest.NewRequest("GET", "/"+out.Artifact.ID+"/v1/"+p, nil)
		req.Host = "example.com:8081"
		start := time.Now()
		files.ServeHTTP(rr, req)
		return rr.Body.String(), time.Since(start)
	}
	if b, _ := get("ok.md?render"); !strings.Contains(b, "<h1>Fine</h1>") {
		t.Fatalf("ok.md: %.200s", b)
	}
	if b, d := get("slow.md?render"); !strings.Contains(b, "<pre>[a]([a](") || d > time.Second {
		t.Errorf("slow.md took %v: %.200s", d, b)
	}
	if b, d := get("slow.md?render"); !strings.Contains(b, "<pre>[a]([a](") || d > 50*time.Millisecond {
		t.Errorf("slow.md again took %v (should be known slow): %.200s", d, b)
	}
	for len(mdSlot) > 0 { // the first render still runs; then it's free for the others
		time.Sleep(50 * time.Millisecond)
	}
	if b, _ := get("ok.md?render"); !strings.Contains(b, "<h1>Fine</h1>") {
		t.Errorf("ok.md after: %.200s", b)
	}
}

// An upload is bounded: in size, by the disk's free space, and in time without sending.
func TestUploadBounds(t *testing.T) {
	a, app, _ := newTestApp(t)
	defer func(m, d int64, i time.Duration) { uploadMax, diskSpare, uploadIdle = m, d, i }(uploadMax, diskSpare, uploadIdle)
	listed := func() int { l, _ := a.store.List("", "", ""); return len(l) }

	uploadMax = 1 << 10
	body, ct := multipartBody(t, nil, map[string]string{"big.txt": strings.Repeat("x", 2<<10)})
	if rr := post(app, body, ct); rr.Code != http.StatusRequestEntityTooLarge || listed() != 0 {
		t.Errorf("too big: %d %s, %d listed", rr.Code, rr.Body, listed())
	}
	uploadMax = 8 << 30

	diskSpare = 1 << 62
	body, ct = multipartBody(t, nil, map[string]string{"a.txt": "x"})
	if rr := post(app, body, ct); rr.Code != http.StatusInsufficientStorage || listed() != 0 {
		t.Errorf("disk full: %d, %d listed", rr.Code, listed())
	}
	diskSpare = 2 << 30

	// Sends a part, then nothing: dropped, and nothing is published
	uploadIdle = 200 * time.Millisecond
	srv := httptest.NewServer(app)
	defer srv.Close()
	c, err := net.Dial("tcp", srv.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	fmt.Fprint(c, "POST /api/artifacts HTTP/1.1\r\nHost: example.com\r\nContent-Type: multipart/form-data; boundary=B\r\nContent-Length: 100000\r\n\r\n"+
		"--B\r\nContent-Disposition: form-data; name=\"file\"; filename=\"a.txt\"\r\n\r\nhalf")
	c.SetReadDeadline(time.Now().Add(5 * time.Second))
	start := time.Now()
	line, _ := bufio.NewReader(c).ReadString('\n') // the server gives up on it and answers
	if d := time.Since(start); d > 3*time.Second || !strings.Contains(line, " 408 ") || listed() != 0 {
		t.Errorf("a stalled upload held on for %v (%q); %d listed", d, line, listed())
	}
	if left, _ := os.ReadDir(filepath.Join(a.store.dir, ".tmp")); len(left) != 0 {
		t.Errorf("left in .tmp: %v", left)
	}
}

// One data folder, one artitail
func TestLockDir(t *testing.T) {
	dir := t.TempDir()
	f, err := lockDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if g, err := lockDir(dir); err == nil {
		g.Close()
		t.Fatal("locked twice")
	}
	f.Close()
	if g, err := lockDir(dir); err != nil {
		t.Errorf("not free after close: %v", err)
	} else {
		g.Close()
	}
}

// An upload that fails on the disk doesn't tell the client where the data folder is
func TestUploadErrorNamesNoPath(t *testing.T) {
	a, app, _ := newTestApp(t)
	body, ct := multipartBody(t, nil, map[string]string{strings.Repeat("n", 300) + ".html": "x"}) // too long a name for the disk
	rr := post(app, body, ct)
	if rr.Code < 400 || strings.Contains(rr.Body.String(), a.store.dir) || strings.Contains(rr.Body.String(), "/") {
		t.Errorf("%d %s", rr.Code, rr.Body)
	}
}
