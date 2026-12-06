package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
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

// logBuf holds what a test logs (other goroutines may log meanwhile).
type logBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *logBuf) Write(p []byte) (int, error) { l.mu.Lock(); defer l.mu.Unlock(); return l.b.Write(p) }
func (l *logBuf) String() string              { l.mu.Lock(); defer l.mu.Unlock(); return l.b.String() }
func (l *logBuf) Reset()                      { l.mu.Lock(); defer l.mu.Unlock(); l.b.Reset() }

func captureLog(t *testing.T) *logBuf {
	l := &logBuf{}
	log.SetOutput(l)
	refusals.Lock() // a fresh log: none of its lines left out for earlier tests' (logLimited)
	refusals.n = map[string]int{}
	refusals.Unlock()
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	return l
}

// A file name with a newline can't forge a log line: errors that may carry one are logged quoted. Opening a
// share link logs nothing (the internet can open them without end).
func TestLogLinesQuoted(t *testing.T) {
	buf := captureLog(t)
	forged := "a.html\n2026/01/01 00:00:00 audit: forged"
	(&App{}).httpErr(httptest.NewRecorder(), httptest.NewRequest("GET", "/", nil), fmt.Errorf("duplicate file name: %s", forged))
	serverErr(httptest.NewRecorder(), httptest.NewRequest("GET", "/", nil), "x", &fs.PathError{Op: "open", Path: "/d/" + forged, Err: fs.ErrPermission})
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

// Deleting, backups, sharing and owner-only refusals each leave one "audit:" line saying who.
func TestAuditLog(t *testing.T) {
	buf := captureLog(t)
	a, app, _ := newShareApp(t)
	a.who = func(r *http.Request) string { return "dev-" + r.Header.Get("X-Owner") }
	a.share = &shareNode{st: a.share.st, settings: &settingsFile{path: filepath.Join(t.TempDir(), "s.json")}, handler: func(string) http.Handler { return http.NotFoundHandler() },
		listen: func(context.Context, func(string, string)) (net.Listener, string, func(), error) {
			ln, err := net.Listen("tcp", "127.0.0.1:0")
			return ln, "http://x", func() { ln.Close() }, err
		}}
	m := publish(t, app, "", map[string]string{"a.html": "1"})
	publish(t, app, m.ID, map[string]string{"a.html": "2"})
	publish(t, app, m.ID, map[string]string{"a.html": "3"})
	o := makeShare(t, app, m.ID, `{"days":1}`)
	steps := []struct {
		method, path, body string
		hdr                []string
		line               string
	}{
		{"DELETE", "/api/shares/" + o.Token, "", nil, `audit: "dev-" revoked share link ` + o.Token[:4] + "…"},
		{"DELETE", "/api/shares/" + o.Token, "", []string{"X-Owner", "no"}, `audit: "dev-no" refused DELETE /api/shares/{token} (owner only)`},
		{"POST", "/api/share", `{"on":true}`, page, `audit: "dev-" turned sharing on`},
		{"POST", "/api/share", `{"on":false}`, page, `audit: "dev-" turned sharing off`},
		{"DELETE", "/api/artifacts/" + m.ID + "/versions/1", "", nil, `audit: "dev-" deleted ` + m.ID + " v1"},
		{"GET", "/api/export", "", nil, `audit: "dev-" exported a backup of 1 artifacts`},
		{"POST", "/api/import", "", []string{"Content-Type", "application/zip"}, ""}, // junk: nothing imported
		{"DELETE", "/api/artifacts/" + m.ID + "?latest=3", "", nil, `audit: "dev-" deleted ` + m.ID},
	}
	var zip []byte
	for _, s := range steps {
		buf.Reset()
		rec := do(app, s.method, s.path, s.body, s.hdr...)
		if s.path == "/api/export" {
			zip = rec.Body.Bytes()
		}
		if got := buf.String(); s.line != "" && !strings.Contains(got, s.line+"\n") || s.line == "" && strings.Contains(got, "audit:") {
			t.Errorf("%s %s: %d, logged %q", s.method, s.path, rec.Code, got)
		}
	}
	buf.Reset()
	if rec := do(app, "POST", "/api/import", string(zip), "Content-Type", "application/zip"); !strings.Contains(buf.String(), `audit: "dev-" imported a backup: 1 added, 0 already here, 0 failed`) {
		t.Errorf("import: %d, logged %q", rec.Code, buf.String())
	}
	m = publish(t, app, "", map[string]string{"a.html": "1"})
	publish(t, app, m.ID, map[string]string{"a.html": "2"})
	buf.Reset()
	if _, isErr := call(t, mcpClient(t, a), "delete_version", map[string]any{"id": m.ID, "version": 1}); isErr || !strings.Contains(buf.String(), `audit: "dev-" deleted `+m.ID+" v1 (MCP)") {
		t.Errorf("MCP delete_version: logged %q", buf.String())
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

// What the page can be refused for is said in Japanese; an agent over MCP still gets the English.
func TestRefusalsInJapanese(t *testing.T) {
	a, app, _ := newShareApp(t)
	m := publish(t, app, "", map[string]string{"a.html": "x"})
	for i := range commentsMax {
		if _, err := a.store.AddComment(m.ID, 1, nil, fmt.Sprint(i), "me"); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []struct {
		method, path, body string
		hdr                []string
		code               int
		text               string
	}{
		{"PATCH", "/api/artifacts/" + m.ID, `{"title":" "}`, nil, 400, "タイトルを空にはできません"},
		{"PATCH", "/api/artifacts/" + m.ID, `{"project":"a\nb"}`, nil, 400, "プロジェクト名は"},
		{"GET", "/api/artifacts/000000000000", "", nil, 404, "見つかりません"},
		{"DELETE", "/api/artifacts/" + m.ID + "/versions/x", "", nil, 404, "見つかりません"},
		{"DELETE", "/api/artifacts/" + m.ID + "/versions/1", "", nil, 400, "ただ一つの版は"},
		{"POST", "/api/import", "junk", []string{"Content-Type", "application/zip"}, 400, "zip ファイルではありません"},
		{"POST", "/api/artifacts/" + m.ID + "/comments", `{"version":1,"text":"x"}`, page, 400, "コメントは 100 件まで"},
	} {
		if rec := do(app, c.method, c.path, c.body, c.hdr...); rec.Code != c.code || !strings.Contains(rec.Body.String(), c.text) {
			t.Errorf("%s %s: %d %s", c.method, c.path, rec.Code, rec.Body)
		}
	}
	a.share.st.On = false
	if rec := do(app, "POST", "/api/artifacts/"+m.ID+"/shares", `{"days":1}`, page...); rec.Code != 409 || !strings.Contains(rec.Body.String(), "共有がオフです") {
		t.Errorf("sharing off: %d %s", rec.Code, rec.Body)
	}
	if text, _ := call(t, mcpClient(t, a), "update_artifact", map[string]any{"id": m.ID, "title": " "}); text != "title can't be empty" {
		t.Errorf("MCP: %s", text)
	}
}

func TestBotOf(t *testing.T) {
	who := func(n *tailcfg.Node) *apitype.WhoIsResponse { return &apitype.WhoIsResponse{Node: n} }
	for name, c := range map[string]struct {
		w    *apitype.WhoIsResponse
		id   string
		want bool
	}{
		"a tagged device (Grok Bot)": {who(&tailcfg.Node{StableID: "nBOT", Tags: []string{"tag:grokbot"}}), "nBOT", true},
		"a person's device":          {who(&tailcfg.Node{StableID: "nME", User: 7}), "nME", false},
		"unknown device":             {&apitype.WhoIsResponse{}, "", true},
		"no answer from WhoIs":       {nil, "", true},
	} {
		if id, bot := botOf(c.w); id != c.id || bot != c.want {
			t.Errorf("%s: %q %v", name, id, bot)
		}
	}
}

// botApp: the device is X-Node, a bot (tagged) when X-Bot is set; a bot is never the owner (isOwnerOf).
func botApp(t *testing.T) (*App, http.Handler) {
	a, _, _ := newTestApp(t)
	a.node = func(r *http.Request) (string, bool) { return r.Header.Get("X-Node"), r.Header.Get("X-Bot") != "" }
	a.owner = func(r *http.Request) bool { return r.Header.Get("X-Bot") == "" }
	return a, a.Handler(nil)
}

var bot1, bot2 = []string{"X-Node", "n-bot1", "X-Bot", "1"}, []string{"X-Node", "n-bot2", "X-Bot", "1"}

// A bot (a tagged device) may publish new artifacts, and read, list, edit and publish new versions of the ones
// it made; nothing else. A person's device keeps all it could do. The creator is kept, and never sent.
func TestBotIsPublishOnly(t *testing.T) {
	a, app := botApp(t)
	var sent strings.Builder // every response: none may name the creator
	req := func(method, path, body string, hdr ...string) *httptest.ResponseRecorder {
		rec := do(app, method, path, body, hdr...)
		sent.WriteString(rec.Body.String())
		return rec
	}
	pub := func(id string, hdr ...string) *httptest.ResponseRecorder {
		body, ct := multipartBody(t, map[string]string{"id": id}, map[string]string{"a.html": "x"})
		rec := post(app, body, ct, hdr...)
		sent.WriteString(rec.Body.String())
		return rec
	}
	other := publish(t, app, "", map[string]string{"a.html": "x"}).ID // a person's; no creator, as before this change
	rec := pub("", bot1...)
	var out struct{ Artifact *Meta }
	if json.Unmarshal(rec.Body.Bytes(), &out); rec.Code != 200 || out.Artifact == nil {
		t.Fatalf("a bot's new artifact: %d %s", rec.Code, rec.Body)
	}
	own := out.Artifact.ID
	nobody := []string{"X-Bot", "1"} // a bot whose id the lookup didn't give: matches no creator, not even none
	ownPage := append(slices.Clone(page), bot1...)
	for _, c := range []struct {
		hdr                []string
		method, path, body string
		code               int
	}{
		{bot1, "GET", "/api/artifacts/" + own, "", 200},
		{bot1, "GET", "/api/artifacts/" + other, "", 404}, // not found, as an id not in use: 404 below
		{bot2, "GET", "/api/artifacts/" + own, "", 404},
		{nobody, "GET", "/api/artifacts/" + other, "", 503}, // a lookup that failed: try again
		{bot1, "GET", "/api/artifacts/000000000000", "", 404},
		{bot1, "PATCH", "/api/artifacts/" + own, `{"title":"mine"}`, 200},
		{bot1, "PATCH", "/api/artifacts/" + other, `{"title":"x"}`, 404},
		{bot1, "DELETE", "/api/artifacts/" + own + "/versions/1", "", 403},
		{bot1, "DELETE", "/api/artifacts/" + own + "?latest=1", "", 403},
		{ownPage, "POST", "/api/artifacts/" + own + "/comments", `{"version":1,"text":"x"}`, 403},
		{bot1, "GET", "/api/export", "", 403},
		{append([]string{"Content-Type", "application/zip"}, bot1...), "POST", "/api/import", "PK", 403},
		{bot1, "GET", "/api/artifacts/" + own + "/versions/1/zip", "", 403},
		{bot1, "GET", "/api/artifacts/" + own + "/thumb?v=1", "", 403},
		{bot1, "GET", "/api/shares", "", 403},
		{bot1, "GET", "/", "", 200}, // the page; what it asks for is refused
	} {
		rec := req(c.method, c.path, c.body, c.hdr...)
		if rec.Code != c.code || c.code == 403 && !strings.Contains(rec.Body.String(), "bot") || c.code == 404 && rec.Body.String() != "見つかりません\n" || c.code == 503 && !strings.Contains(rec.Body.String(), "もう一度") {
			t.Errorf("%v %s %s: %d %s", c.hdr, c.method, c.path, rec.Code, rec.Body)
		}
	}
	if rec := pub(own, bot1...); rec.Code != 200 {
		t.Errorf("a new version of its own: %d %s", rec.Code, rec.Body)
	}
	if rec := pub(other, bot1...); rec.Code != 404 {
		t.Errorf("a new version of another's: %d %s", rec.Code, rec.Body)
	}
	if m, _ := a.store.Get(other); m.Version != 1 || m.Title != "a.html" {
		t.Errorf("another's changed: %+v", m)
	}
	list := func(hdr ...string) (ids []string) {
		var l struct{ Artifacts []*Meta }
		json.Unmarshal(req("GET", "/api/artifacts", "", hdr...).Body.Bytes(), &l)
		for _, m := range l.Artifacts {
			ids = append(ids, m.ID)
		}
		return ids
	}
	if got := list(bot1...); !slices.Equal(got, []string{own}) || len(list()) != 2 || len(list(nobody...)) != 0 || len(list(bot2...)) != 0 {
		t.Errorf("lists: bot %v, person %v", got, list())
	}
	// A person may do all of it to a bot's artifact; its creator stays through each change
	if rec := req("POST", "/api/artifacts/"+own+"/comments", `{"version":1,"text":"x"}`, page...); rec.Code != 200 {
		t.Errorf("a person's comment: %d %s", rec.Code, rec.Body)
	}
	if rec := req("PATCH", "/api/artifacts/"+own, `{"title":"edited"}`); rec.Code != 200 {
		t.Errorf("a person's edit: %d %s", rec.Code, rec.Body)
	}
	if rec := req("DELETE", "/api/artifacts/"+own+"/versions/1", ""); rec.Code != 200 {
		t.Errorf("a person's delete: %d %s", rec.Code, rec.Body)
	}
	if m, _ := a.store.Get(own); m.Creator != "n-bot1" || m.Title != "edited" {
		t.Errorf("creator after changes: %q (%s)", m.Creator, m.Title)
	}
	if b, _ := os.ReadFile(filepath.Join(a.store.dir, own, "meta.json")); !strings.Contains(string(b), `"creator_node": "n-bot1"`) {
		t.Errorf("meta.json: %s", b)
	}
	if strings.Contains(sent.String(), "n-bot1") || strings.Contains(sent.String(), "creator_node") {
		t.Errorf("the creator was sent")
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

// A bot is held to what it made on the files host too (its own node), when the tailnet's ACL lets it reach it:
// another's or an unused id is not found alike, and a person still reads every one.
func TestBotOnFilesHost(t *testing.T) {
	a, app := botApp(t)
	a.filesNode = a.node
	files := a.FilesHandler()
	other := publish(t, app, "", map[string]string{"a.html": "theirs"}).ID
	body, ct := multipartBody(t, map[string]string{"title": "t"}, map[string]string{"a.html": "mine"})
	var out struct{ Artifact *Meta }
	json.Unmarshal(post(app, body, ct, bot1...).Body.Bytes(), &out)
	own := out.Artifact.ID
	buf := captureLog(t)
	for _, c := range []struct {
		hdr  []string
		path string
		code int
	}{
		{bot1, "/" + own + "/v1/a.html", 200},
		{bot1, "/" + own + "/latest/", 302},
		{bot1, "/" + other + "/v1/a.html", 404},
		{bot1, "/" + other + "/latest/", 404}, // no redirect naming its entry
		{bot1, "/000000000000/v1/a.html", 404},
		{bot2, "/" + own + "/v1/a.html", 404},
		{[]string{"X-Bot", "1"}, "/" + own + "/v1/a.html", 503}, // a lookup that failed: try again
		{nil, "/" + other + "/v1/a.html", 200},
		{nil, "/" + own + "/v1/a.html", 200},
	} {
		if rec := do(files, "GET", "http://example.com:8081"+c.path, "", c.hdr...); rec.Code != c.code {
			t.Errorf("%v %s: %d %s", c.hdr, c.path, rec.Code, rec.Body)
		}
	}
	if n := strings.Count(buf.String(), "refused files"); n != 3 { // the three of existing ids; none for the unused one
		t.Errorf("refusals logged: %d\n%s", n, buf)
	}
}

// A bot's edit is checked on the artifact it writes, under the store's lock (an id deleted and restored meanwhile
// is the restored one's); and a bot's project joins only its own projects' spelling, not the owner's it can't see.
func TestBotEditAndProjectInStore(t *testing.T) {
	a, app := botApp(t)
	other := publish(t, app, "", map[string]string{"a.html": "x"}).ID
	title := "x"
	if _, err := a.store.Edit(other, device{"n-bot1", true}, &title, nil, nil, nil); !errors.Is(err, errNotYours) {
		t.Errorf("a bot's edit of another's: %v", err)
	}
	p := "SecretProj"
	a.store.Edit(other, device{}, nil, nil, nil, &p)
	body, ct := multipartBody(t, map[string]string{"title": "t", "project": "secretproj"}, map[string]string{"a.html": "x"})
	var out struct{ Artifact *Meta }
	json.Unmarshal(post(app, body, ct, bot1...).Body.Bytes(), &out)
	if out.Artifact == nil || out.Artifact.Project != "secretproj" {
		t.Fatalf("a bot's project took the owner's spelling: %+v", out.Artifact)
	}
	own := out.Artifact.ID
	p = "SECRETPROJ"
	if m, err := a.store.Edit(own, device{"n-bot1", true}, nil, nil, nil, &p); err != nil || m.Project != "SECRETPROJ" {
		t.Errorf("a bot's edit took another's spelling: %v %+v", err, m)
	}
	body, ct = multipartBody(t, map[string]string{"title": "t2", "project": "secretPROJ"}, map[string]string{"a.html": "x"})
	json.Unmarshal(post(app, body, ct, bot1...).Body.Bytes(), &out)
	if out.Artifact.Project != "SECRETPROJ" {
		t.Errorf("a bot's project didn't join its own: %q", out.Artifact.Project)
	}
	body, ct = multipartBody(t, map[string]string{"title": "t3", "project": "secretproj"}, map[string]string{"a.html": "x"})
	json.Unmarshal(post(app, body, ct).Body.Bytes(), &out)
	if out.Artifact.Project != "SecretProj" {
		t.Errorf("a person's project didn't join the people's spelling (a bot's took over): %q", out.Artifact.Project)
	}
	// The spelling asked for stays when some artifact already has it, after a bot spelled it otherwise.
	p = "SecretProj"
	if m, err := a.store.Edit(out.Artifact.ID, device{}, nil, nil, nil, &p); err != nil || m.Project != "SecretProj" {
		t.Errorf("a person couldn't move an artifact back to the project: %v %+v", err, m)
	}
}

// Refusals and bad requests are logged a few a minute per caller, then once that more were left out.
func TestLogLimited(t *testing.T) {
	buf := captureLog(t)
	for range refusalsPerMinute + 10 {
		logLimited("bot", "audit: x")
		logLimited("person", "audit: y")
	}
	// A minute can turn over meanwhile: then a few more of a new minute
	if n := strings.Count(buf.String(), "audit: x"); n < refusalsPerMinute || n > refusalsPerMinute+10 || !strings.Contains(buf.String(), `"bot": more this minute left out`) {
		t.Errorf("%d lines of x:\n%s", n, buf)
	}
	if strings.Count(buf.String(), "audit: y") < refusalsPerMinute {
		t.Error("one caller's lines limited another's")
	}
	// A caller's own bad requests leave its refusals their room
	buf.Reset()
	refused("bot", "z")
	if !strings.Contains(buf.String(), `audit: "bot" refused z`) {
		t.Errorf("a refusal was left out after bad requests:\n%s", buf)
	}
}

// A bot's MCP tool name is the client's: logged quoted, it can't write a line of its own into the audit log.
func TestBotCantForgeALogLine(t *testing.T) {
	a, _ := botApp(t)
	mcp := a.Handler(a.MCPHandler())
	buf := captureLog(t)
	name := "x\\n2026/01/01 00:00:00 audit: \\\"owner\\\" deleted 0123456789ab"
	do(mcp, "POST", "/mcp", `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"`+name+`","arguments":{}}}`,
		append(bot1, "Content-Type", "application/json", "Accept", "application/json, text/event-stream")...)
	if lines := strings.Split(strings.TrimSpace(buf.String()), "\n"); len(lines) != 1 || !strings.Contains(lines[0], "refused MCP") {
		t.Errorf("%d lines:\n%s", len(lines), buf)
	}
}
