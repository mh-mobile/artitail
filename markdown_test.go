package main

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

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

// A panic in goldmark answers 500 for that page; the server stays up and the next page renders.
func TestMarkdownPanic(t *testing.T) {
	_, app, files := newTestApp(t)
	body, ct := multipartBody(t, nil, map[string]string{"a.md": "# A"})
	var out struct{ Artifact Meta }
	json.Unmarshal(post(app, body, ct).Body.Bytes(), &out)
	get := func() *httptest.ResponseRecorder {
		rr, req := httptest.NewRecorder(), httptest.NewRequest("GET", "/"+out.Artifact.ID+"/v1/a.md?render", nil)
		req.Host = "example.com:8081"
		files.ServeHTTP(rr, req)
		return rr
	}
	defer func(m goldmark.Markdown) { md = m }(md)
	md = goldmark.New(goldmark.WithParserOptions(parser.WithASTTransformers(util.Prioritized(panicky{}, 1))))
	if rr := get(); rr.Code != 500 || strings.Contains(rr.Body.String(), "<h1>") {
		t.Errorf("%d %s", rr.Code, rr.Body)
	}
	md = goldmark.New()
	if rr := get(); rr.Code != 200 || !strings.Contains(rr.Body.String(), "<h1>A</h1>") {
		t.Errorf("after: %d %s", rr.Code, rr.Body)
	}
}

type panicky struct{}

func (panicky) Transform(*ast.Document, text.Reader, parser.Context) { panic("boom") }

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
