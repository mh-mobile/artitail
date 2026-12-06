package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tailscale.com/client/tailscale/apitype"
	"tailscale.com/ipn/ipnstate"
	"tailscale.com/tailcfg"
	"tailscale.com/types/views"
)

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
	if csp := rr.Header().Get("Content-Security-Policy"); !strings.HasPrefix(csp, "sandbox") || !strings.Contains(csp, "allow-popups-to-escape-sandbox") {
		t.Fatalf("html must be sandboxed, its links opening working tabs: %v", rr.Header())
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
		r := httptest.NewRequest("DELETE", "/api/artifacts/"+m.ID+"?latest=2", nil)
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

// The app, files and share hosts tell browsers to use HTTPS only; -dev serves plain HTTP on localhost, so not there.
func TestHSTS(t *testing.T) {
	a, app, files := newTestApp(t)
	a.shares = &Shares{}
	for name, h := range map[string]http.Handler{"app": app, "files": files, "share": a.ShareHandler("http://example.com:8082")} {
		if v := do(h, "GET", "/", "").Header().Get("Strict-Transport-Security"); v != "" {
			t.Errorf("%s over http: %q", name, v)
		}
	}
	a.appURL, a.filesURL = "https://example.com", "https://example.com"
	for name, h := range map[string]http.Handler{"app": a.Handler(nil), "files": a.FilesHandler(), "share": a.ShareHandler("https://example.com")} {
		if v := do(h, "GET", "/", "").Header().Get("Strict-Transport-Security"); v != "max-age=31536000" {
			t.Errorf("%s: %q", name, v)
		}
	}
}

// The API answers only the app's own page and non-browser clients, also for reads: not another site (an artifact,
// or another device's site on the tailnet, which is same-site). Links into the app still open it.
func TestAPIReadsRefuseOtherSites(t *testing.T) {
	_, app, _ := newTestApp(t)
	m := publish(t, app, "", map[string]string{"a.html": "x"})
	for _, p := range []string{"/api/artifacts", "/api/artifacts/" + m.ID, "/api/artifacts/" + m.ID + "/versions/1/zip", "/api/export"} {
		for site, want := range map[string]int{"cross-site": 403, "same-site": 403, "same-origin": 200, "none": 200, "": 200} {
			for _, method := range []string{"GET", "HEAD"} {
				if rec := do(app, method, p, "", "Sec-Fetch-Site", site); rec.Code != want {
					t.Errorf("%s %s from %q: %d", method, p, site, rec.Code)
				}
			}
		}
	}
	if rec := do(app, "GET", "/", "", "Sec-Fetch-Site", "cross-site"); rec.Code != 200 {
		t.Errorf("a link into the app: %d", rec.Code)
	}
}

// A file name with a newline can't forge a log line: errors that may carry one are logged quoted. Opening a
// share link logs nothing (the internet can open them without end).
func TestLogLinesQuoted(t *testing.T) {
	var buf bytes.Buffer
	log.SetOutput(&buf)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	forged := "a.html\n2026/01/01 00:00:00 audit: forged"
	httpErr(httptest.NewRecorder(), fmt.Errorf("duplicate file name: %s", forged))
	serverErr(httptest.NewRecorder(), "x", &fs.PathError{Op: "open", Path: "/d/" + forged, Err: fs.ErrPermission})
	pathless(&fs.PathError{Op: "open", Path: "/d/" + forged, Err: fs.ErrPermission})
	if strings.Count(buf.String(), "\n") != 3 || strings.Count(buf.String(), "audit: forged") != 3 { // one line each
		t.Errorf("log:\n%s", buf.String())
	}

	_, app, sh := newShareApp(t)
	m := publish(t, app, "", map[string]string{"index.html": "x"})
	o := makeShare(t, app, m.ID, `{"days":1}`)
	buf.Reset()
	if rec := do(sh, "GET", "/s/"+o.Token+"/", ""); rec.Code != 302 || strings.Contains(buf.String(), m.ID) {
		t.Errorf("open: %d, logged %q", rec.Code, buf.String())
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
	if err := a.store.Delete(id, 1); err != nil {
		t.Fatal(err)
	}
	ran := false
	a.store.inArtifact(id, 1, func() { ran = true })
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

func TestIsOwnerOf(t *testing.T) {
	me := &ipnstate.PeerStatus{UserID: 7}
	who := func(n *tailcfg.Node) *apitype.WhoIsResponse { return &apitype.WhoIsResponse{Node: n} }
	tagged := views.SliceOf([]string{"tag:server"})
	for name, c := range map[string]struct {
		w    *apitype.WhoIsResponse
		self *ipnstate.PeerStatus
		want bool
	}{
		"my device":            {who(&tailcfg.Node{User: 7}), me, true},
		"someone else's":       {who(&tailcfg.Node{User: 8}), me, false},
		"a tagged device":      {who(&tailcfg.Node{User: 7, Tags: []string{"tag:ci"}}), me, false},
		"this node tagged":     {who(&tailcfg.Node{User: 7}), &ipnstate.PeerStatus{UserID: 7, Tags: &tagged}, false},
		"no user on this node": {who(&tailcfg.Node{User: 0}), &ipnstate.PeerStatus{}, false},
		"unknown device":       {&apitype.WhoIsResponse{}, me, false},
		"no answer from WhoIs": {nil, me, false},
		"no status of our own": {who(&tailcfg.Node{User: 7}), nil, false},
	} {
		if got := isOwnerOf(c.w, c.self); got != c.want {
			t.Errorf("%s: %v", name, got)
		}
	}
}

// A JSON body is one object and nothing more: not null (a no-op that looks like it worked), no trailing data.
func TestDecodeBodyOneObject(t *testing.T) {
	_, app, _ := newTestApp(t)
	m := publish(t, app, "", map[string]string{"a.html": "x"})
	for _, b := range []string{`null`, `{"title":"x"}}`, `{"title":"x"} {}`, `[]`, `{"title":"x"}]`} {
		if rec := do(app, "PATCH", "/api/artifacts/"+m.ID, b, page...); rec.Code != 400 {
			t.Errorf("%s: %d", b, rec.Code)
		}
	}
	if rec := do(app, "PATCH", "/api/artifacts/"+m.ID, " {\"title\":\"ok\"}\n", page...); rec.Code != 200 {
		t.Errorf("one object: %d %s", rec.Code, rec.Body)
	}
}
