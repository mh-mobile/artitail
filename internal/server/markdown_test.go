package server

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"artitail/internal/store"
)

func TestMarkdownRender(t *testing.T) {
	_, app, files := newTestApp(t)
	src := "# Title\n\n| a | b |\n|---|---|\n| 1 | 2 |\n\n- [x] done\n\n<script>alert(1)</script>\n\n<img src=x onerror=alert(1)>\n\n" +
		"[bad](javascript:alert(1)) [ext](https://example.org/) [sib](other.md#s) ![i](pic.png)\n"
	body, ct := multipartBody(t, nil, map[string]string{"notes.md": src, "x.html": "<script>1</script>"})
	var out struct{ Artifact store.Meta }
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
	for _, want := range []string{`<h1 id="title">Title</h1>`, "<table>", `type="checkbox"`, `href="https://example.org/" target="_blank"`, `href="other.md?render#s"`, `src="pic.png"`, `name="viewport"`} {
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

// A page made of a version's entry (rendered, or its source) has the artifact's title, on the files host and a
// share link alike; another file's page has the file's name.
func TestMarkdownPageTitle(t *testing.T) {
	a, app, sh := newShareApp(t)
	body, ct := multipartBody(t, map[string]string{"title": "設計 <メモ>", "entry": "docs/notes.md"}, map[string]string{"docs/notes.md": "# A", "other.md": "# B"})
	m := publishOK(t, app, body, ct)
	tok := makeShare(t, app, m.ID, `{"days":1}`).Token
	files := a.FilesHandler()
	for _, c := range []struct {
		h          http.Handler
		host, p, t string
	}{
		{files, "example.com:8081", "/" + m.ID + "/v1/docs/notes.md?render", "設計 &lt;メモ&gt;"},
		{files, "example.com:8081", "/" + m.ID + "/latest/docs/notes.md?source", "設計 &lt;メモ&gt;"},
		{files, "example.com:8081", "/" + m.ID + "/v1/other.md?render", "other.md"},
		{sh, "example.com:8082", "/s/" + tok + "/docs/notes.md?render", "設計 &lt;メモ&gt;"},
		{sh, "example.com:8082", "/s/" + tok + "/other.md?render", "other.md"},
	} {
		rr, req := httptest.NewRecorder(), httptest.NewRequest("GET", c.p, nil)
		req.Host = c.host
		c.h.ServeHTTP(rr, req)
		if !strings.Contains(rr.Body.String(), "<title>"+c.t+"</title>") {
			t.Errorf("%s: %d %.300s", c.p, rr.Code, rr.Body)
		}
	}
}

// Headings get ids as GitHub makes them, Japanese ones too, so a list of contents finds them. The id is made of
// the text shown: a link's text (not its URL), entities resolved, a code span as typed, no raw HTML or images.
func TestMarkdownHeadingIDs(t *testing.T) {
	_, app, files := newTestApp(t)
	src := "- [概要](#概要)\n\n# 概要\n\n## 概要\n\n## Hello, World!\n\n## API の使い方（例）\n\n## 2. **太字** と `code`\n\nSetext 見出し\n---\n" +
		"\n## [Setup](https://example.com/setup)\n\n## Setup\n\n## Q&amp;A &#x41; \\*x\\*\n\n## [手順](#手順) の `a&amp;b`\n\n## <span>raw</span> HTML ![logo](x.png)\n"
	body, ct := multipartBody(t, nil, map[string]string{"toc.md": src})
	var out struct{ Artifact store.Meta }
	json.Unmarshal(post(app, body, ct).Body.Bytes(), &out)
	rr, req := httptest.NewRecorder(), httptest.NewRequest("GET", "/"+out.Artifact.ID+"/v1/toc.md?render", nil)
	req.Host = "example.com:8081"
	files.ServeHTTP(rr, req)
	for _, want := range []string{`<h1 id="概要">`, `<h2 id="概要-1">`, `<h2 id="hello-world">`, `<h2 id="api-の使い方例">`, `<h2 id="2-太字-と-code">`, `<h2 id="setext-見出し">`, `href="#%E6%A6%82%E8%A6%81"`,
		`<h2 id="setup"><a href="https://example.com/setup"`, `<h2 id="setup-1">Setup`, `<h2 id="qa-a-x">`, `<h2 id="手順-の-aampb">`, `<h2 id="raw-html">`} {
		if !strings.Contains(rr.Body.String(), want) {
			t.Errorf("lacks %s", want)
		}
	}
	if t.Failed() {
		t.Log(rr.Body)
	}
}

// Images from other sites show on the private files host, but not on a share link's page: the internet reads it,
// and an image's site would learn who opened the link.
func TestMarkdownImagesOnShareLinks(t *testing.T) {
	a, app, sh := newShareApp(t)
	m := publish(t, app, "", map[string]string{"a.md": "# hi\n\n![x](https://example.org/x.png) ![y](y.png)"})
	o := makeShare(t, app, m.ID, `{"version":1,"days":1}`)
	rec := do(sh, "GET", "/s/"+o.Token+"/a.md?render", "")
	if csp := rec.Header().Get("Content-Security-Policy"); rec.Code != 200 || !strings.HasSuffix(csp, "; img-src "+shareBase+" data:") {
		t.Errorf("share link: %d %s", rec.Code, csp)
	}
	rr, req := httptest.NewRecorder(), httptest.NewRequest("GET", "/"+m.ID+"/v1/a.md?render", nil)
	req.Host = "example.com:8081"
	a.FilesHandler().ServeHTTP(rr, req)
	if csp := rr.Header().Get("Content-Security-Policy"); rr.Code != 200 || !strings.HasSuffix(csp, "; img-src http://example.com:8081 data: https:") {
		t.Errorf("files host: %d %s", rr.Code, csp)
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
	var out struct{ Artifact store.Meta }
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

// A crash in a render (a panic in goldmark, or running out of memory) shows the source, as a slow render does;
// the server stays up and the next file renders.
func TestMarkdownPanic(t *testing.T) {
	a, app, files := newTestApp(t)
	body, ct := multipartBody(t, nil, map[string]string{"a.md": "# A"})
	var out struct{ Artifact store.Meta }
	json.Unmarshal(post(app, body, ct).Body.Bytes(), &out)
	get := func() *httptest.ResponseRecorder {
		rr, req := httptest.NewRecorder(), httptest.NewRequest("GET", "/"+out.Artifact.ID+"/v1/a.md?render", nil)
		req.Host = "example.com:8081"
		files.ServeHTTP(rr, req)
		return rr
	}
	crash := filepath.Join(t.TempDir(), "crash")
	os.WriteFile(crash, []byte("#!/bin/sh\necho 'panic: boom' >&2\nexit 2\n"), 0o755)
	defer func(f func() (string, error), r time.Duration) { mdChild, mdRetry = f, r }(mdChild, mdRetry)
	mdChild = func() (string, error) { return crash, nil }
	if rr := get(); rr.Code != 200 || !strings.Contains(rr.Body.String(), "<pre># A") {
		t.Errorf("%d %s", rr.Code, rr.Body)
	}
	// Its log line names the file quoted: a newline in the name can't forge a line
	buf := captureLog(t)
	forged, err := a.Store.Publish(&store.Meta{Title: "t"}, func(put func(string, io.Reader) error) error {
		return put("x\n2026-01-01 audit: forged.md", strings.NewReader("# B"))
	})
	if err != nil {
		t.Fatal(err)
	}
	rr, req := httptest.NewRecorder(), httptest.NewRequest("GET", "/"+forged.ID+"/v1/x%0A2026-01-01%20audit:%20forged.md?render", nil)
	req.Host = "example.com:8081"
	files.ServeHTTP(rr, req)
	if l := buf.String(); rr.Code != 200 || !strings.Contains(l, "audit: forged") || strings.Contains(l, "\n2026-01-01") {
		t.Errorf("%d, log:\n%s", rr.Code, l)
	}
	mdRetry = 0 // not known as failed any more
	// The renderer can't start (an upgrade removed this program's file while it runs): the source, not an error
	mdChild = func() (string, error) { return filepath.Join(t.TempDir(), "gone"), nil }
	if rr := get(); rr.Code != 200 || !strings.Contains(rr.Body.String(), "<pre># A") {
		t.Errorf("can't start: %d %s", rr.Code, rr.Body)
	}
	mdChild = os.Executable
	if rr := get(); rr.Code != 200 || !strings.Contains(rr.Body.String(), `<h1 id="a">A</h1>`) {
		t.Errorf("after: %d %s", rr.Code, rr.Body)
	}
}

// A render bounded in memory and output: a table whose rows goldmark pads to a header of 1,000 columns (44 KB made
// 4 GB in the renderer and 200 MB of HTML) is shown as source, and so is a page past mdOutMax.
func TestMarkdownTooLarge(t *testing.T) {
	_, app, files := newTestApp(t)
	defer func(n int, w time.Duration) { mdOutMax, mdWait = n, w }(mdOutMax, mdWait)
	mdWait = time.Minute // ok.md's 400,000 cells take seconds under -race on a busy runner: it must render, not time out
	table := func(rows int) string {
		return strings.Repeat("|a", 1000) + "|\n" + strings.Repeat("|-", 1000) + "|\n" + strings.Repeat("a\n", rows)
	}
	m := publish(t, app, "", map[string]string{"ok.md": table(400), "cells.md": table(mdMaxCells/1000 + 1), "padded.md": table(20_000), "long.md": strings.Repeat("Some text.\n\n", 200)})
	get := func(p string) string {
		rr, req := httptest.NewRecorder(), httptest.NewRequest("GET", "/"+m.ID+"/v1/"+p+"?render", nil)
		req.Host = "example.com:8081"
		files.ServeHTTP(rr, req)
		return rr.Body.String()
	}
	if b := get("ok.md"); !strings.Contains(b, "<table>") {
		t.Errorf("ok.md: %.200s", b)
	}
	for _, p := range []string{"cells.md", "padded.md"} {
		if b := get(p); !strings.Contains(b, "<pre>|a|a|") {
			t.Errorf("%s: %.200s", p, b)
		}
	}
	mdOutMax = 1000
	if b := get("long.md"); !strings.Contains(b, "<pre>Some text.") {
		t.Errorf("long.md: %.200s", b)
	}

	// The child itself: stopped at mdMemMax, not when the render is done (4 GB)
	exe, _ := os.Executable()
	cmd := exec.Command(exe)
	cmd.Env = []string{mdChildEnv + "=1"}
	cmd.Stdin = strings.NewReader(table(20_000))
	if err := cmd.Run(); err == nil {
		t.Error("the padded table rendered")
	}
	if rss := cmd.ProcessState.SysUsage().(*syscall.Rusage).Maxrss; !raceOn && rss > mdMemMax+256<<20 { // bytes on macOS
		t.Errorf("the render child took %d MB", rss>>20)
	}
}

// A Markdown file that takes too long to render is shown as source, at once from then on; its render is stopped,
// so others render right away.
func TestMarkdownTooSlow(t *testing.T) {
	_, app, files := newTestApp(t)
	defer func(w time.Duration) { mdWait = w }(mdWait)
	// A render child starts in ms, but can take over a second on a loaded Mac under -race
	mdWait = 3 * time.Second
	body, ct := multipartBody(t, nil, map[string]string{"ok.md": "# Fine", "slow.md": strings.Repeat("[a](", 40_000)}) // ~16 s
	var out struct{ Artifact store.Meta }
	json.Unmarshal(post(app, body, ct).Body.Bytes(), &out)
	get := func(p string) (string, time.Duration) {
		rr, req := httptest.NewRecorder(), httptest.NewRequest("GET", "/"+out.Artifact.ID+"/v1/"+p, nil)
		req.Host = "example.com:8081"
		start := time.Now()
		files.ServeHTTP(rr, req)
		return rr.Body.String(), time.Since(start)
	}
	if b, _ := get("ok.md?render"); !strings.Contains(b, `<h1 id="fine">Fine</h1>`) {
		t.Fatalf("ok.md: %.200s", b)
	}
	if b, d := get("slow.md?render"); !strings.Contains(b, "<pre>[a]([a](") || d > mdWait+time.Second {
		t.Errorf("slow.md took %v: %.200s", d, b)
	}
	if b, d := get("slow.md?render"); !strings.Contains(b, "<pre>[a]([a](") || d > mdWait/6 {
		t.Errorf("slow.md again took %v (should be known slow): %.200s", d, b)
	}
	if len(mdSlot) != 0 {
		t.Error("the slow render still holds its slot")
	}
	if b, _ := get("ok.md?render"); !strings.Contains(b, `<h1 id="fine">Fine</h1>`) {
		t.Errorf("ok.md after: %.200s", b)
	}
}

// A file seen too slow once (a render child slow to start on a busy Mac, say) is rendered again after mdRetry,
// not shown as source until the next restart.
func TestMarkdownSlowRetried(t *testing.T) {
	_, app, files := newTestApp(t)
	defer func(w, r time.Duration, c func() (string, error)) { mdWait, mdRetry, mdChild = w, r, c }(mdWait, mdRetry, mdChild)
	stuck := filepath.Join(t.TempDir(), "stuck")
	os.WriteFile(stuck, []byte("#!/bin/sh\nexec /bin/sleep 30\n"), 0o755) // exec: stopping it stops the sleep
	body, ct := multipartBody(t, nil, map[string]string{"a.md": "# A"})
	var out struct{ Artifact store.Meta }
	json.Unmarshal(post(app, body, ct).Body.Bytes(), &out)
	get := func() string {
		rr, req := httptest.NewRecorder(), httptest.NewRequest("GET", "/"+out.Artifact.ID+"/v1/a.md?render", nil)
		req.Host = "example.com:8081"
		files.ServeHTTP(rr, req)
		return rr.Body.String()
	}
	mdWait, mdChild = 500*time.Millisecond, func() (string, error) { return stuck, nil }
	if b := get(); !strings.Contains(b, "<pre># A") {
		t.Fatalf("slow: %.200s", b)
	}
	mdWait, mdChild = 5*time.Second, os.Executable
	if b := get(); !strings.Contains(b, "<pre># A") {
		t.Errorf("known slow, before mdRetry: %.200s", b)
	}
	mdRetry = 0
	if b := get(); !strings.Contains(b, `<h1 id="a">A</h1>`) {
		t.Errorf("after mdRetry: %.200s", b)
	}
}

// The bundled mermaid runs on pages people open, so it is pinned: upstream's mermaid@12.3.0 dist/mermaid.min.js,
// byte for byte (as published on npm). A changed file fails here; an update changes the file, mermaidJS and
// this hash together.
func TestMermaidPinned(t *testing.T) {
	const want = "336df803d87a38b70a01e736e666c8f7601d2ce42f5e47c8fafe5d721074b9a3"
	if mermaidJS != "mermaid-12.3.0.min.js" {
		t.Errorf("mermaidJS is %s: update the hash with it", mermaidJS)
	}
	r, err := gzip.NewReader(bytes.NewReader(mermaidGz))
	if err != nil {
		t.Fatal(err)
	}
	h := sha256.New()
	if _, err := io.Copy(h, r); err != nil {
		t.Fatal(err)
	}
	if got := hex.EncodeToString(h.Sum(nil)); got != want {
		t.Errorf("mermaid is %s, pinned %s", got, want)
	}
}

// A render whose reader went away is stopped, and the file isn't taken for a slow one (it would show as source
// to everyone for mdRetry). While both slots are taken, a file shows as source, whole.
func TestMarkdownReaderGone(t *testing.T) {
	_, app, files := newTestApp(t)
	defer func(w time.Duration) { mdWait = w }(mdWait)
	mdWait = 3 * time.Second
	body, ct := multipartBody(t, nil, map[string]string{"slow.md": strings.Repeat("[a](", 40_000), "ok.md": "# Fine"})
	var out struct{ Artifact store.Meta }
	json.Unmarshal(post(app, body, ct).Body.Bytes(), &out)
	get := func(ctx context.Context, p string) string {
		rr, req := httptest.NewRecorder(), httptest.NewRequest("GET", "/"+out.Artifact.ID+"/v1/"+p, nil).WithContext(ctx)
		req.Host = "example.com:8081"
		files.ServeHTTP(rr, req)
		return rr.Body.String()
	}
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	start := time.Now()
	get(ctx, "slow.md?render")
	if d := time.Since(start); d > time.Second {
		t.Errorf("the render went on for %v after its reader left", d)
	}
	mdSlow.Range(func(k, _ any) bool {
		if strings.Contains(k.(string), out.Artifact.ID) {
			t.Errorf("taken for slow: %s", k)
		}
		return true
	})
	mdSlot <- struct{}{}
	mdSlot <- struct{}{}
	defer func() { <-mdSlot; <-mdSlot }()
	mdWait = 100 * time.Millisecond
	if b := get(context.Background(), "ok.md?render"); !strings.Contains(b, "<pre># Fine</pre>") {
		t.Errorf("no slot: %.300s", b)
	}
}

// A failure seen long ago is forgotten when another is noted: the map doesn't grow for good.
func TestMarkdownSlowForgets(t *testing.T) {
	mdSlow.Store("old", time.Now().Add(-mdRetry-time.Minute))
	slow("new")
	defer mdSlow.Delete("new")
	if _, ok := mdSlow.Load("old"); ok {
		t.Error("an entry past mdRetry stays")
	}
}

// ?keys (the owner's viewer) puts keys.js in an HTML page, after its doctype (before it, the page would lose its
// standards mode), and in a rendered Markdown page; not without it, not on a share link, not a download.
func TestKeysRelay(t *testing.T) {
	a, app, sh := newShareApp(t)
	m := publish(t, app, "", map[string]string{"index.html": "\ufeff<!DOCTYPE html>\n<html><p>hi</p>", "bare.html": "<p>no doctype</p>",
		"a.md": "# hi", "u16.html": "\xff\xfe<\x00p\x00>\x00"})
	get := func(p string) *httptest.ResponseRecorder {
		rr, req := httptest.NewRecorder(), httptest.NewRequest("GET", "/"+m.ID+"/v1/"+p, nil)
		req.Host = "example.com:8081"
		a.FilesHandler().ServeHTTP(rr, req)
		return rr
	}
	tag := `<script src="http://example.com:8081/_/keys.js"></script>`
	if b := get("index.html?keys").Body.String(); b != "\ufeff<!DOCTYPE html>"+tag+"\n<html><p>hi</p>" {
		t.Errorf("html: %q", b)
	}
	if b := get("bare.html?keys").Body.String(); b != tag+"<p>no doctype</p>" {
		t.Errorf("no doctype: %q", b)
	}
	if rr := get("index.html?keys"); rr.Header().Get("ETag") == get("index.html").Header().Get("ETag") {
		t.Errorf("same ETag with and without the tag")
	}
	for _, p := range []string{"index.html", "index.html?keys&download", "u16.html?keys"} {
		if b := get(p).Body.String(); strings.Contains(b, "keys.js") {
			t.Errorf("%s: %q", p, b)
		}
	}
	rr := get("a.md?render&keys")
	if csp := rr.Header().Get("Content-Security-Policy"); !strings.Contains(rr.Body.String(), tag) || !strings.Contains(csp, "allow-scripts") || !strings.Contains(csp, "script-src http://example.com:8081/_/;") {
		t.Errorf("markdown: %s\n%s", csp, rr.Body)
	}
	o := makeShare(t, app, m.ID, `{"version":1,"days":1}`)
	for _, p := range []string{"index.html?keys", "a.md?render&keys"} {
		if b := do(sh, "GET", "/s/"+o.Token+"/"+p, "").Body.String(); strings.Contains(b, "keys.js") {
			t.Errorf("share link %s: %q", p, b)
		}
	}
}
