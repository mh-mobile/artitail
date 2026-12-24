package server

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"artitail/internal/store"
)

func TestSourceView(t *testing.T) {
	_, app, files := newTestApp(t)
	body, ct := multipartBody(t, map[string]string{"title": "S"}, map[string]string{"index.html": "<script>alert(1)</script>", "x.bin": "a\x00b"})
	var got struct{ Artifact store.Meta }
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

// Files are readable by the artifact's own pages (sandboxed: origin "null", with a Referer under its id) and the
// app, not by another artifact's page or another site's: sandboxed, they are "null" too.
func TestFilesCORS(t *testing.T) {
	a, app, sh := newShareApp(t)
	files := a.FilesHandler()
	m := publish(t, app, "", map[string]string{"index.html": "x", "data.json": "{}"})
	other := publish(t, app, "", map[string]string{"index.html": "y"})
	link := "/s/" + makeShare(t, app, m.ID, `{"days":1}`).Token + "/data.json"
	for _, c := range []struct {
		h                     http.Handler
		path, origin, referer string
		want                  string
	}{
		{files, "/" + m.ID + "/v1/data.json", "null", a.FilesURL + "/" + m.ID + "/v1/index.html", "null"},
		{files, "/" + m.ID + "/latest/data.json", "null", a.FilesURL + "/" + m.ID + "/v1/index.html", "null"},
		{files, "/" + m.ID + "/v1/data.json", "null", a.FilesURL + "/" + other.ID + "/v1/index.html", ""}, // another artifact's page
		{files, "/" + m.ID + "/v1/data.json", "null", a.FilesURL + "/" + m.ID + "0/v1/index.html", ""},
		{files, "/" + m.ID + "/v1/data.json", "null", "http://evil.example/", ""},
		{files, "/" + m.ID + "/v1/data.json", "null", "", ""},
		{files, "/" + m.ID + "/v1/data.json", "null", a.FilesURL + ".evil.example/", ""},
		// By the key in a page's address: Chrome and Firefox send no Referer from a sandboxed page
		{files, "/" + m.ID + "~" + pageKey(m.ID) + "/v1/data.json", "null", "", "null"},
		{files, "/" + m.ID + "~" + pageKey(m.ID) + "/latest/data.json", "null", "", "null"},
		{files, "/" + m.ID + "~" + pageKey(other.ID) + "/v1/data.json", "null", "", ""}, // another artifact's key
		{files, "/" + m.ID + "~/v1/data.json", "null", "", ""},
		{files, "/" + m.ID + "~" + pageKey(m.ID) + "/v1/data.json", "http://evil.example", "", ""},
		{files, "/" + m.ID + "/v1/data.json", a.AppURL, "", a.AppURL},
		{files, "/" + m.ID + "/v1/data.json", "http://evil.example", "", ""},
		{files, "/" + m.ID + "/v1/data.json", "", "", ""},
		{sh, link, "null", "", "null"}, // public anyway, and no Referer is sent there
		{sh, link, a.AppURL, "", ""},
		{sh, link, "http://evil.example", "", ""},
	} {
		rec := do(c.h, "GET", c.path, "", "Origin", c.origin, "Referer", c.referer)
		if got := rec.Header().Get("Access-Control-Allow-Origin"); rec.Code != 200 || got != c.want || !strings.Contains(rec.Header().Get("Vary"), "Origin") {
			t.Errorf("%s from %q (%q): %d, allowed %q, Vary %q", c.path, c.origin, c.referer, rec.Code, got, rec.Header().Get("Vary"))
		}
	}
	// A file not there (a version deleted since a save was sent, one a page may do without): the app's page and the
	// artifact's own read the 404, others nothing. A page's fetch with a header of its own asks first; what isn't a read is refused
	own, bare := "/"+m.ID+"~"+pageKey(m.ID), "/"+m.ID
	for _, c := range []struct {
		h                                   http.Handler
		method, path, origin, referer, want string
		code                                int
	}{
		{files, "GET", bare + "/v9/data.json", a.AppURL, "", a.AppURL, 404},
		{files, "GET", bare + "/v9/data.json", "null", "", "", 404},
		{files, "GET", bare + "/v9/data.json", "http://evil.example", "", "", 404},
		{files, "GET", own + "/v1/optional.json", "null", "", "null", 404},
		{files, "GET", bare + "/v1/optional.json", "null", a.FilesURL + bare + "/v1/index.html", "null", 404},
		{files, "GET", bare + "/v1/optional.json", "null", a.FilesURL + "/" + other.ID + "/v1/index.html", "", 404},
		{sh, "GET", link + "x", "null", "", "null", 404},
		{files, "OPTIONS", own + "/v1/data.json", "null", "", "null", 204},
		{files, "OPTIONS", bare + "/v1/data.json", "null", "", "", 204},
		{sh, "OPTIONS", link, "null", "", "null", 204},
		{files, "POST", own + "/v1/data.json", "null", "", "null", 405},
		{files, "DELETE", own + "/v1/data.json", "null", "", "null", 405},
		{sh, "PUT", link, "null", "", "null", 405},
	} {
		rec := do(c.h, c.method, c.path, "", "Origin", c.origin, "Referer", c.referer, "Access-Control-Request-Headers", "content-type")
		got, asked := rec.Header().Get("Access-Control-Allow-Origin"), rec.Header().Get("Access-Control-Allow-Headers")
		if rec.Code != c.code || got != c.want || (asked == "content-type") != (c.method == "OPTIONS" && c.want != "") || c.method != "GET" && rec.Body.String() == "{}" {
			t.Errorf("%s %s from %q (%q): %d, allowed %q, headers %q: %s", c.method, c.path, c.origin, c.referer, rec.Code, got, asked, rec.Body)
		}
	}
	// Its version's address alone leads to the entry, asked for by the key there too, or it would read nothing
	for from, want := range map[string]string{own + "/v1/": own + "/v1/", own + "/latest": own + "/latest/", bare + "/v1/": bare + "/v1/"} {
		if rec := do(files, "GET", from, "", "Origin", "null"); rec.Code != 302 || !strings.HasPrefix(rec.Header().Get("Location"), want) {
			t.Errorf("%s: %d, to %s", from, rec.Code, rec.Header().Get("Location"))
		}
	}
}

// A page shown is sent to the address with its key, and only a page shown: what asks for it otherwise (the app to send
// it, another page's fetch) gets the file, and doesn't learn the key.
func TestPageKey(t *testing.T) {
	a, app, sh := newShareApp(t)
	files := a.FilesHandler()
	m := publish(t, app, "", map[string]string{"index.html": "x", "sub/図 1.html": "y", "a.svg": "<svg/>", "p.pdf": "%PDF", "n.md": "# n"})
	k := "/" + m.ID + "~" + pageKey(m.ID)
	for _, c := range []struct{ path, mode, want string }{
		{"/v1/index.html?keys", "navigate", k + "/v1/index.html?keys"},
		{"/latest/index.html", "navigate", k + "/latest/index.html"},
		{"~old/v1/index.html", "navigate", k + "/v1/index.html"}, // from before a restart
		{"/v1/sub/%E5%9B%B3%201.html", "navigate", k + "/v1/sub/%E5%9B%B3%201.html"},
		{"/v1/a.svg", "navigate", k + "/v1/a.svg"},
		{"~" + pageKey(m.ID) + "/v1/index.html", "navigate", ""},
		{"/v1/index.html", "cors", ""},
		{"/v1/index.html", "", ""},
		{"/v1/index.html?download", "navigate", ""},
		{"/v1/index.html?source", "navigate", ""},
		{"/v1/n.md?render", "navigate", ""},
		{"/v1/p.pdf", "navigate", ""},
	} {
		rec := do(files, "GET", "/"+m.ID+c.path, "", "Sec-Fetch-Mode", c.mode)
		if got := rec.Header().Get("Location"); got != c.want || c.want == "" && rec.Code != 200 || c.want != "" && (rec.Code != 302 || rec.Header().Get("Cache-Control") != "no-store") {
			t.Errorf("%s %s: %d to %q, %s", c.mode, c.path, rec.Code, got, rec.Header().Get("Cache-Control"))
		}
	}
	// Safari and the app name the page in the Referer: shown as it is, so what it reads by a whole address (/<id>/…) is
	// read too
	for ua, want := range map[string]int{
		"Mozilla/5.0 (iPhone; CPU iPhone OS 18_7 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Mobile/15E148":         200,
		"Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/27.0 Safari/605.1.15": 200,
		"Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/150.0.0.0 Safari/537.36": 302,
		"Mozilla/5.0 (Macintosh; Intel Mac OS X 10.15; rv:150.0) Gecko/20100101 Firefox/150.0":                                  302,
	} {
		if rec := do(files, "GET", "/"+m.ID+"/v1/index.html", "", "Sec-Fetch-Mode", "navigate", "User-Agent", ua); rec.Code != want {
			t.Errorf("%s: %d", ua, rec.Code)
		}
	}
	if rec := do(files, "GET", "/"+m.ID+"/v1/index.html", "", "Sec-Fetch-Mode", "navigate", "User-Agent", "Mozilla/5.0 (iPhone; CPU iPhone OS 18_5 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.5 Mobile/15E148 Safari/604.1",
		"Accept", "text/html,application/xhtml+xml,application/xml;q=0.9,image/avif,image/webp,image/apng,*/*;q=0.8"); rec.Code != 302 {
		t.Errorf("Chrome's device mode: %d", rec.Code)
	}
	// A page another one's link leads to doesn't learn where from
	if p := do(files, "GET", k+"/v1/index.html", "").Header().Get("Referrer-Policy"); p != "no-referrer" {
		t.Errorf("Referrer-Policy %q", p)
	}
	if rec := do(sh, "GET", "/s/"+makeShare(t, app, m.ID, `{"days":1}`).Token+"/index.html", "", "Sec-Fetch-Mode", "navigate"); rec.Code != 200 {
		t.Errorf("shared: %d %s", rec.Code, rec.Header().Get("Location"))
	}
}

// latest/ is checked with the server every time, and what it checks by changes with the version: after the
// latest is deleted, a browser holding it gets the older version, not a 304.
func TestLatestRevalidates(t *testing.T) {
	_, app, files := newTestApp(t)
	m := publish(t, app, "", map[string]string{"index.html": "one"})
	publish(t, app, m.ID, map[string]string{"index.html": "two"})
	rec := do(files, "GET", "/"+m.ID+"/latest/index.html", "")
	etag := rec.Header().Get("ETag")
	if rec.Body.String() != "two" || rec.Header().Get("Cache-Control") != "no-cache" || etag == "" {
		t.Fatalf("latest: %q %v", rec.Body, rec.Header())
	}
	if strings.Contains(etag, "-") || len(etag) != 26 { // a hash: a share link's viewer doesn't see the inode
		t.Errorf("ETag %s", etag)
	}
	if rec := do(files, "GET", "/"+m.ID+"/latest/index.html", "", "If-None-Match", etag); rec.Code != 304 {
		t.Errorf("unchanged: %d", rec.Code)
	}
	if rec := do(app, "DELETE", "/api/artifacts/"+m.ID+"/versions/2", ""); rec.Code != 200 {
		t.Fatalf("delete: %d", rec.Code)
	}
	for _, h := range [][]string{{"If-None-Match", etag}, {"If-Modified-Since", time.Now().Add(time.Hour).UTC().Format(http.TimeFormat)}} {
		if rec := do(files, "GET", "/"+m.ID+"/latest/index.html", "", h...); rec.Code != 200 || rec.Body.String() != "one" {
			t.Errorf("%s after the delete: %d %q", h[0], rec.Code, rec.Body)
		}
	}
}

// A numbered version's media are kept a year; a document isn't, with its sandbox policy: a later fix of the
// policy reaches pages already seen (revalidated by ETag, 304 while unchanged).
func TestDocumentsRevalidate(t *testing.T) {
	_, app, files := newTestApp(t)
	m := publish(t, app, "", map[string]string{"index.html": "x", "a.svg": "<svg/>", "f.xml": "<x/>", "b.png": "png", "c.mp4": "mp4", "app.js": "1", "app.css": "a{}", "d.json": "{}"})
	for name, want := range map[string]string{"index.html": "no-cache", "a.svg": "no-cache", "f.xml": "no-cache", "b.png": "immutable", "c.mp4": "immutable",
		"app.js": "immutable", "app.css": "immutable", "d.json": "immutable"} { // run by a page, never under their own CSP
		rec := do(files, "GET", "/"+m.ID+"/v1/"+name, "")
		if !strings.Contains(rec.Header().Get("Cache-Control"), want) {
			t.Errorf("%s: %q", name, rec.Header().Get("Cache-Control"))
		}
		if rec := do(files, "GET", "/"+m.ID+"/v1/"+name, "", "If-None-Match", rec.Header().Get("ETag")); rec.Code != 304 {
			t.Errorf("%s unchanged: %d", name, rec.Code)
		}
	}
}

// Over the size shown as source or rendered, a short page says so: never the file itself, whose HTML would run.
func TestTooLargeToShow(t *testing.T) {
	_, app, files := newTestApp(t)
	big := "<script>run()</script>" + strings.Repeat("x", mdMax)
	m := publish(t, app, "", map[string]string{"index.html": big, "notes.md": big})
	for _, p := range []string{"index.html?source", "notes.md?source", "notes.md?render"} {
		rec := do(files, "GET", "/"+m.ID+"/v1/"+p, "")
		if b := rec.Body.String(); rec.Code != 200 || strings.Contains(b, "<script>") || !strings.Contains(b, "表示できません") ||
			!strings.HasPrefix(rec.Header().Get("Content-Security-Policy"), "sandbox;") || rec.Header().Get("Cache-Control") != "no-cache" {
			t.Errorf("%s: %d %v %.200s", p, rec.Code, rec.Header(), b)
		}
	}
}

// The source says its language, as a rendered page does: a screen reader picks its voice by it (too large, too: said
// in the language asked for)
func TestSourceLang(t *testing.T) {
	_, app, files := newTestApp(t)
	m := publish(t, app, "", map[string]string{"index.html": "<p>hello</p>", "ja.html": "<p>こんにちは</p>", "big.html": strings.Repeat("x", mdMax+1)})
	for _, c := range []struct{ file, accept, want string }{{"index.html", "", "en"}, {"ja.html", "en", "ja"}, {"big.html", "ja", "ja"}, {"big.html", "en", "en"}} {
		if b := do(files, "GET", "/"+m.ID+"/v1/"+c.file+"?source", "", "Accept-Language", c.accept).Body.String(); !strings.HasPrefix(b, `<!doctype html><html lang="`+c.want+`">`) {
			t.Errorf("%s (%s): %.80s", c.file, c.accept, b)
		}
	}
}

// A page on the files origin can't send its URL (with the artifact's id, the key to it) to the sites it links
// to or loads from: same-origin sends it to this host only (where it lets the page read its files, TestFilesCORS);
// the share origin says no-referrer on every answer (TestShareLinks).
func TestFilesNoReferrer(t *testing.T) {
	_, app, files := newTestApp(t)
	m := publish(t, app, "", map[string]string{"index.html": "<a href=https://example.org>x</a>", "a.md": "![](https://example.org/x.png)"})
	for _, p := range []string{"/" + m.ID + "/v1/index.html", "/" + m.ID + "/latest/a.md?render", "/" + m.ID + "/v1/nope"} {
		if rec := do(files, "GET", p, ""); rec.Header().Get("Referrer-Policy") != "same-origin" {
			t.Errorf("%s: %d %v", p, rec.Code, rec.Header())
		}
	}
}

// A download the client stops reading is dropped after uploadIdle, so it doesn't hold its file open (and a
// deleted one's disk space): a file, and a version's zip.
func TestDownloadDroppedWhenNotRead(t *testing.T) {
	defer func(d time.Duration) { uploadIdle = d }(uploadIdle)
	uploadIdle = 200 * time.Millisecond
	_, app, files := newTestApp(t)
	m := publish(t, app, "", map[string]string{"a.mp4": strings.Repeat("x", 32<<20)}) // more than socket buffers hold
	for _, c := range []struct {
		h http.Handler
		p string
	}{{files, "/" + m.ID + "/v1/a.mp4"}, {app, "/api/artifacts/" + m.ID + "/versions/1/zip"}} {
		h, p := c.h, c.p
		srv := httptest.NewServer(h)
		req, _ := http.NewRequest("GET", srv.URL+p, nil)
		req.Host = "example.com"
		res, err := http.DefaultClient.Do(req)
		if err != nil || res.StatusCode != 200 {
			t.Fatalf("%s: %v %v", p, err, res)
		}
		time.Sleep(time.Second) // reads nothing
		if n, err := io.Copy(io.Discard, res.Body); err == nil {
			t.Errorf("%s: all %d bytes, after the client read nothing for 1 s", p, n)
		}
		res.Body.Close()
		srv.Close()
	}
}
