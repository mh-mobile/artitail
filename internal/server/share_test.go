package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"artitail/internal/store"

	"golang.org/x/text/unicode/norm"
)

const shareBase = "http://example.com:8082" // httptest requests go to example.com

func newShareApp(t *testing.T) (*App, http.Handler, http.Handler) {
	a, _, _ := newTestApp(t)
	var err error
	if a.Shares, err = LoadShares(filepath.Join(a.Store.Dir(), ".shares.json")); err != nil {
		t.Fatal(err)
	}
	a.Store.Deleted = a.Shares.Forget
	a.Share = &ShareNode{st: ShareStatus{On: true, State: "on", URL: shareBase}}
	a.Owner = func(r *http.Request) (bool, error) { return r.Header.Get("X-Owner") != "no", nil } // links are the owner's
	return a, a.Handler(nil), a.ShareHandler(shareBase)
}

func publish(t *testing.T, app http.Handler, id string, files map[string]string) *store.Meta {
	t.Helper()
	body, ct := multipartBody(t, map[string]string{"id": id}, files)
	rec := post(app, body, ct)
	var out struct{ Artifact *store.Meta }
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || out.Artifact == nil {
		t.Fatalf("publish: %d %s", rec.Code, rec.Body)
	}
	return out.Artifact
}

func makeShare(t *testing.T, app http.Handler, id, body string) shareOut {
	t.Helper()
	rec := do(app, "POST", "/api/artifacts/"+id+"/shares", body, page...)
	var o shareOut
	if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &o) != nil {
		t.Fatalf("share: %d %s", rec.Code, rec.Body)
	}
	return o
}

func TestShareLinks(t *testing.T) {
	a, app, sh := newShareApp(t)
	m := publish(t, app, "", map[string]string{"index.html": "<p>one", "data.json": "{}"})
	o := makeShare(t, app, m.ID, `{"version":0,"days":7}`)
	if o.Version != 1 || o.URL != shareBase+"/s/"+o.Token+"/" || len(o.Token) != 22 || o.Expires.Before(time.Now().Add(6*24*time.Hour)) {
		t.Fatalf("share = %+v", o)
	}
	publish(t, app, m.ID, map[string]string{"index.html": "<p>two"}) // the link stays on v1
	p := "/s/" + o.Token + "/"

	rec := do(sh, "GET", p, "")
	if rec.Code != 302 || rec.Header().Get("Location") != p+"index.html" {
		t.Fatalf("entry: %d %s", rec.Code, rec.Header().Get("Location"))
	}
	rec = do(sh, "GET", p+"index.html", "")
	if rec.Code != 200 || rec.Body.String() != "<p>one" || !strings.HasPrefix(rec.Header().Get("Content-Security-Policy"), "sandbox") {
		t.Fatalf("file: %d %q %v", rec.Code, rec.Body, rec.Header())
	}
	for _, q := range []string{"index.html", "index.html?source"} {
		if c := do(sh, "GET", p+q, "").Header().Get("Cache-Control"); c != "no-store" {
			t.Errorf("%s: Cache-Control %q", q, c)
		}
	}

	// Every answer, even errors, keeps search engines and referrers out
	for _, u := range []string{p + "index.html", p + "nope", "/", "/robots.txt", "/api/artifacts", "/mcp",
		"/s/" + o.Token, "/s/" + o.Token + "/../../" + m.ID + "/v2/index.html", "/s/" + o.Token + "/%2e%2e/meta.json",
		"/s/" + o.Token + "/..%2Fv2%2Findex.html", "/s//" + o.Token + "/index.html", "/s/" + strings.ToUpper(o.Token) + "/index.html",
		"/s/" + o.Token + "x/index.html", "/" + m.ID + "/v1/index.html"} {
		rec := do(sh, "GET", u, "")
		if rec.Header().Get("X-Robots-Tag") != "noindex, nofollow, noarchive" || rec.Header().Get("Referrer-Policy") != "no-referrer" {
			t.Errorf("%s: headers %v", u, rec.Header())
		}
		if u == "/s/"+o.Token { // no slash: to the entry, as with one
			if rec.Code != 302 {
				t.Errorf("%s: %d", u, rec.Code)
			}
		} else if u != p+"index.html" && rec.Code != 404 {
			t.Errorf("%s: %d %q", u, rec.Code, rec.Body)
		}
	}
	if rec := do(sh, "POST", p+"index.html", ""); rec.Code != 405 {
		t.Errorf("POST: %d", rec.Code)
	}
	r := httptest.NewRequest("GET", p+"index.html", nil)
	r.Host = "other.example.com" // another name pointed here
	rec = httptest.NewRecorder()
	if sh.ServeHTTP(rec, r); rec.Code != 421 {
		t.Errorf("other host: %d", rec.Code)
	}

	// Listed, then revoked
	var list struct{ Shares []shareOut }
	json.Unmarshal(do(app, "GET", "/api/shares?id="+m.ID, "").Body.Bytes(), &list)
	if len(list.Shares) != 1 || list.Shares[0].Token != o.Token || list.Shares[0].Title == "" {
		t.Fatalf("list: %+v", list)
	}
	if rec := do(app, "DELETE", "/api/shares/"+o.Token, "", "Origin", "http://evil.example"); rec.Code != 403 {
		t.Fatalf("cross-site revoke: %d", rec.Code)
	}
	if rec := do(app, "DELETE", "/api/shares/"+o.Token, ""); rec.Code != 204 {
		t.Fatalf("revoke: %d", rec.Code)
	}
	if rec := do(sh, "GET", p+"index.html", ""); rec.Code != 404 {
		t.Fatalf("revoked: %d", rec.Code)
	}
	// Kept across restarts
	o2 := makeShare(t, app, m.ID, `{"version":2,"days":0,"note":"  for Aさん "}`)
	s2, _ := LoadShares(a.Shares.file)
	if got, ok := s2.Find(o2.Token); !ok || got.Version != 2 || !got.Expires.IsZero() || got.Note != "for Aさん" {
		t.Fatalf("reloaded: %+v %v", got, ok)
	}
	// The note can change; nothing else
	if rec := do(app, "PATCH", "/api/shares/"+o2.Token, `{"note":" Bさん "}`, page...); rec.Code != 200 || a.mustFind(t, o2.Token).Note != "Bさん" {
		t.Fatalf("note: %d %s", rec.Code, rec.Body)
	}
	if rec := do(app, "PATCH", "/api/shares/"+o2.Token, `{"note":"x","version":2}`, page...); rec.Code != 400 {
		t.Errorf("other field: %d", rec.Code)
	}
	if rec := do(app, "PATCH", "/api/shares/"+o2.Token, `{"note":"x"}`, "Origin", "http://evil.example"); rec.Code != 403 {
		t.Errorf("cross-site note: %d", rec.Code)
	}
	if rec := do(app, "PATCH", "/api/shares/nope", `{"note":"x"}`, page...); rec.Code != 404 {
		t.Errorf("unknown: %d", rec.Code)
	}
}

// A link asked for again as its answer was lost (its Idempotency-Key) is the one made; asked for with another key,
// otherwise, or once that one was revoked, another. The key isn't sent.
func TestShareMadeOnce(t *testing.T) {
	a, app, _ := newShareApp(t)
	m := publish(t, app, "", map[string]string{"a.md": "# hi"})
	ask := func(key, body string) string {
		t.Helper()
		rec := do(app, "POST", "/api/artifacts/"+m.ID+"/shares", body, append([]string{"Idempotency-Key", key}, page...)...)
		var o shareOut
		if json.Unmarshal(rec.Body.Bytes(), &o); rec.Code != 200 || o.Key != "" {
			t.Fatalf("%d %s", rec.Code, rec.Body)
		}
		return o.Token
	}
	const body = `{"version":0,"days":7,"note":"n"}`
	one := ask("k1", body)
	publish(t, app, m.ID, map[string]string{"a.md": "# v2"}) // the latest asked for, another by now: still the one made
	if ask("k1", body) != one {
		t.Error("sent again: another link")
	}
	if ask("k2", body) == one || ask("k1", `{"version":0,"days":1,"note":"n"}`) == one || len(a.Shares.List(m.ID)) != 3 {
		t.Errorf("asked for otherwise: %d links", len(a.Shares.List(m.ID)))
	}
	if rec := do(app, "GET", "/api/shares", ""); strings.Contains(rec.Body.String(), `"key"`) {
		t.Errorf("the key is sent: %s", rec.Body)
	}
	a.Shares.Remove(one)
	two := ask("k1", body)
	if two == one {
		t.Error("a revoked link given")
	}
	for i, x := range a.Shares.list {
		if x.Token == two {
			a.Shares.list[i].Expires = time.Now().Add(-time.Hour)
		}
	}
	if ask("k1", body) == two {
		t.Error("an expired link given")
	}
}

func TestShareRefuses(t *testing.T) {
	a, app, sh := newShareApp(t)
	m := publish(t, app, "", map[string]string{"a.md": "# hi"})
	publish(t, app, m.ID, map[string]string{"a.md": "# v2"})
	for _, body := range []string{`{"days":3}`, `{"version":9,"days":7}`, `{"version":-1,"days":7}`, `{"days":7}=x`, `{"days":7,"x":1}`, `nope`} {
		if rec := do(app, "POST", "/api/artifacts/"+m.ID+"/shares", body, page...); rec.Code < 400 {
			t.Errorf("%s: %d", body, rec.Code)
		}
	}
	if rec := do(app, "POST", "/api/artifacts/"+m.ID+"/shares", `{"days":7}`, "Origin", "http://evil.example"); rec.Code != 403 {
		t.Errorf("cross-site create: %d", rec.Code)
	}
	if rec := do(app, "POST", "/api/share", `{"on":true}`, "Origin", "http://evil.example"); rec.Code != 403 {
		t.Errorf("cross-site toggle: %d", rec.Code)
	}
	// Not from the page (an agent's curl, a form): refused
	for _, hdr := range [][]string{nil, {"Content-Type", "application/json"}, {"Sec-Fetch-Site", "same-origin", "Content-Type", "text/plain"},
		{"Sec-Fetch-Site", "same-site", "Content-Type", "application/json"}} {
		for _, u := range []string{"/api/share", "/api/artifacts/" + m.ID + "/shares"} {
			if rec := do(app, "POST", u, `{"on":true,"days":7}`, hdr...); rec.Code != 403 {
				t.Errorf("%s %v: %d", u, hdr, rec.Code)
			}
		}
	}

	// Not while sharing is off
	a.Share.st.On = false
	if rec := do(app, "POST", "/api/artifacts/"+m.ID+"/shares", `{"days":7}`, page...); rec.Code != 409 {
		t.Errorf("made while off: %d", rec.Code)
	}
	a.Share.st.On = true

	// Markdown opens rendered, and the rendered page stays out of caches too
	o := makeShare(t, app, m.ID, `{"version":1,"days":1}`)
	p := "/s/" + o.Token + "/"
	if loc := do(sh, "GET", p, "").Header().Get("Location"); loc != p+"a.md?render" {
		t.Fatalf("md entry: %s", loc)
	}
	if rec := do(sh, "GET", p+"a.md?render", ""); rec.Code != 200 || !strings.Contains(rec.Body.String(), "hi") || rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("render: %d %v", rec.Code, rec.Header())
	}

	// Its version deleted: gone, and listed as such
	if rec := do(app, "DELETE", "/api/artifacts/"+m.ID+"/versions/1", ""); rec.Code != 200 {
		t.Fatalf("delete v1: %d", rec.Code)
	}
	if rec := do(sh, "GET", p+"a.md", ""); rec.Code != 404 {
		t.Errorf("deleted version: %d", rec.Code)
	}
	if l := a.Shares.List(m.ID); len(l) != 0 { // dropped with the version
		t.Errorf("kept: %+v", l)
	}

	// Expired
	o = makeShare(t, app, m.ID, `{"days":1}`)
	a.Shares.mu.Lock()
	a.Shares.list[len(a.Shares.list)-1].Expires = time.Now().Add(-time.Second)
	a.Shares.mu.Unlock()
	if rec := do(sh, "GET", "/s/"+o.Token+"/a.md", ""); rec.Code != 410 {
		t.Errorf("expired: %d", rec.Code)
	}
}

// Turning sharing on and off starts and stops the server, and is remembered.
func TestShareToggle(t *testing.T) {
	dir := t.TempDir()
	n := testShareNode(filepath.Join(dir, "settings.json"))
	wait := func(state string) ShareStatus {
		for range 200 {
			if st := n.Status(); st.State == state {
				return st
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatalf("never %s: %+v", state, n.Status())
		return ShareStatus{}
	}
	if st := n.Status(); st.State != "off" {
		t.Errorf("before any Set: %+v", st)
	}
	for range 3 {
		n.Set(true)
	}
	url := wait("on").URL
	if res, err := http.Get(url); err != nil || res.StatusCode != 200 {
		t.Fatalf("on: %v", err)
	}
	if !n.Settings.Load().Share {
		t.Error("not remembered")
	}
	n.Set(false)
	if st := n.Status(); st.State != "off" || n.URL() != "" || n.Settings.Load().Share {
		t.Errorf("off: %+v", st)
	}
	if _, err := http.Get(url); err == nil {
		t.Error("still serving after off")
	}
}

// Off right after on: the starting node's late status writes must not undo "off".
func TestShareOffWins(t *testing.T) {
	n := &ShareNode{Settings: &store.SettingsFile{Path: filepath.Join(t.TempDir(), "settings.json")},
		Listen: func(ctx context.Context, wait func(string, string)) (net.Listener, string, func(), error) {
			for ctx.Err() == nil {
				wait("login", "https://login.example")
			}
			return nil, "", nil, ctx.Err()
		}}
	for range 200 {
		n.Set(true)
		n.Set(false)
		if st := n.Status(); st.State != "off" || st.AuthURL != "" {
			t.Fatalf("after off: %+v", st)
		}
	}
}

// A damaged shares file is set aside, and the app still starts.
func TestSharesFileDamaged(t *testing.T) {
	f := filepath.Join(t.TempDir(), ".shares.json")
	os.WriteFile(f, []byte("[{"), 0o644)
	s, err := LoadShares(f)
	if err != nil || len(s.List("")) != 0 {
		t.Fatalf("load: %v", err)
	}
	if _, err := os.Stat(f + ".bad"); err != nil {
		t.Errorf("not set aside: %v", err)
	}
}

// A deleted artifact's link stays dead, even when the same id comes back from a backup.
func TestShareDiesWithArtifact(t *testing.T) {
	a, app, sh := newShareApp(t)
	m := publish(t, app, "", map[string]string{"index.html": "<p>mine"})
	o := makeShare(t, app, m.ID, `{"days":0}`)
	var zip bytes.Buffer
	if _, err := a.Store.Export(&zip); err != nil {
		t.Fatal(err)
	}
	if rec := do(app, "DELETE", "/api/artifacts/"+m.ID+"?latest=1", ""); rec.Code != 204 {
		t.Fatalf("delete: %d", rec.Code)
	}
	if res, err := a.Store.Import(bytes.NewReader(zip.Bytes()), int64(zip.Len()), true); err != nil || len(res.Added) != 1 {
		t.Fatalf("import: %v %+v", err, res)
	}
	if rec := do(sh, "GET", "/s/"+o.Token+"/index.html", ""); rec.Code != 404 {
		t.Errorf("came back: %d", rec.Code)
	}
}

// Revoking a link cuts a transfer under way, and a reader that stops taking data is let go.
func TestShareCutsTransfers(t *testing.T) {
	a, app, _ := newShareApp(t)
	m := publish(t, app, "", map[string]string{"big.bin": strings.Repeat("x", 8<<20)})
	o := makeShare(t, app, m.ID, `{"days":7}`)
	srv := httptest.NewServer(a.ShareHandler(shareBase))
	defer srv.Close()
	get := func() *http.Response {
		r, _ := http.NewRequest("GET", srv.URL+"/s/"+o.Token+"/big.bin", nil)
		r.Host = "example.com"
		res, err := http.DefaultClient.Do(r)
		if err != nil || res.StatusCode != 200 {
			t.Fatalf("get: %v", err)
		}
		return res
	}
	res := get()
	defer res.Body.Close()
	res.Body.Read(make([]byte, 1024))
	a.Shares.Remove(o.Token)
	if n, _ := io.Copy(io.Discard, res.Body); n >= 8<<20-1024 {
		t.Errorf("revoked, still sent %d bytes", n)
	}
}

// Asset requests are bounded too, though they need no token.
func TestShareAssetSlots(t *testing.T) {
	a, _, _ := newShareApp(t)
	h := a.ShareHandler(shareBase)
	block := make(chan struct{})
	defer close(block)
	for range assetSlots { // hold every asset slot with a writer that never returns
		go h.ServeHTTP(stuckWriter{httptest.NewRecorder(), block}, httptest.NewRequest("GET", "/_/"+mermaidJS, nil))
	}
	time.Sleep(100 * time.Millisecond)
	if rec := do(h, "GET", "/_/"+mermaidJS, ""); rec.Code != 503 {
		t.Errorf("asset slots unbounded: %d", rec.Code)
	}
}

type stuckWriter struct {
	*httptest.ResponseRecorder
	block chan struct{}
}

func (s stuckWriter) Write(p []byte) (int, error) { <-s.block; return len(p), nil }

func (a *App) mustFind(t *testing.T, token string) Share {
	t.Helper()
	sh, ok := a.Shares.Find(token)
	if !ok {
		t.Fatalf("no share %s", token)
	}
	return sh
}

// The share node's login link goes only to the owner: anyone else opening it first could sign it in.
func TestShareLoginLinkOwnerOnly(t *testing.T) {
	a, app, _ := newShareApp(t)
	a.Share = &ShareNode{st: ShareStatus{State: "login", AuthURL: "https://login.tailscale.com/a/secret"}}
	a.Owner = func(r *http.Request) (bool, error) { return r.Header.Get("X-Owner") == "yes", nil }
	for _, p := range []string{"/api/share", "/api/shares"} {
		if b := do(app, "GET", "http://example.com"+p, "").Body.String(); strings.Contains(b, "secret") {
			t.Errorf("%s gave the link to someone else: %s", p, b)
		}
		if b := do(app, "GET", "http://example.com"+p, "", "X-Owner", "yes").Body.String(); !strings.Contains(b, "secret") {
			t.Errorf("%s kept it from the owner: %s", p, b)
		}
	}
}

// If the links can't be dropped on disk, nothing is deleted: a link dropped only in memory would come back
// after a restart (or a restore), showing what was meant to be gone.
func TestDeleteKeepsWhatLinksCantForget(t *testing.T) {
	a, app, sh := newShareApp(t)
	m := publish(t, app, "", map[string]string{"index.html": "<p>one"})
	publish(t, app, m.ID, map[string]string{"index.html": "<p>two"})
	o := makeShare(t, app, m.ID, `{"version":1,"days":7}`)
	file := a.Shares.file
	a.Shares.file = filepath.Join(t.TempDir(), "gone", "shares.json") // can't be written
	for _, p := range []string{"/api/artifacts/" + m.ID + "/versions/1", "/api/artifacts/" + m.ID + "?latest=2"} {
		if rec := do(app, "DELETE", p, ""); rec.Code < 400 || strings.Contains(rec.Body.String(), "/") {
			t.Errorf("DELETE %s: %d %s", p, rec.Code, rec.Body)
		}
		if rec := do(sh, "GET", "/s/"+o.Token+"/", ""); rec.Code >= 400 {
			t.Errorf("after DELETE %s the link (and its version) is gone: %d", p, rec.Code)
		}
	}
	a.Shares.file = file
	if rec := do(app, "DELETE", "/api/artifacts/"+m.ID+"?latest=2", ""); rec.Code >= 400 {
		t.Fatalf("DELETE: %d %s", rec.Code, rec.Body)
	}
	if again, _ := LoadShares(file); len(again.List("")) != 0 {
		t.Errorf("links left on disk: %+v", again.List(""))
	}
}

// A share server that stops (its node or listener went away) says so, instead of showing a dead link as on.
func TestShareServerStopReported(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	n := &ShareNode{Settings: &store.SettingsFile{Path: filepath.Join(t.TempDir(), "s.json")},
		Listen: func(context.Context, func(string, string)) (net.Listener, string, func(), error) {
			return ln, "http://x", func() {}, nil
		},
		Handler: func(string) http.Handler { return http.NotFoundHandler() }}
	if err := n.Set(true); err != nil {
		t.Fatal(err)
	}
	defer n.Set(false)
	for i := 0; n.Status().State != "on"; i++ {
		if i > 200 {
			t.Fatal("never on")
		}
		time.Sleep(10 * time.Millisecond)
	}
	ln.Close()
	for i := 0; n.Status().State != "error"; i++ {
		if i > 200 {
			t.Fatalf("still %+v after the server stopped", n.Status())
		}
		time.Sleep(10 * time.Millisecond)
	}
	if n.Status().URL != "" {
		t.Error("a dead link still shown")
	}
}

// Sharing is the owner's: another tailnet user (or their agent) can't turn it on or off, or make, list, change
// or revoke links.
func TestShareOwnerOnly(t *testing.T) {
	a, app, sh := newShareApp(t)
	a.Share.Settings = &store.SettingsFile{Path: filepath.Join(t.TempDir(), "settings.json")}
	m := publish(t, app, "", map[string]string{"index.html": "<p>one"})
	o := makeShare(t, app, m.ID, `{"days":7,"note":"for B"}`)
	other := append([]string{"X-Owner", "no"}, page...)
	for _, c := range []struct{ method, path, body string }{
		{"GET", "/api/shares", ""},
		{"GET", "/api/shares?id=" + m.ID, ""},
		{"POST", "/api/artifacts/" + m.ID + "/shares", `{"days":7}`},
		{"PATCH", "/api/shares/" + o.Token, `{"note":"x"}`},
		{"DELETE", "/api/shares/" + o.Token, ""},
		{"POST", "/api/share", `{"on":false}`},
	} {
		if rec := do(app, c.method, c.path, c.body, other...); rec.Code != 403 || strings.Contains(rec.Body.String(), o.Token) {
			t.Errorf("%s %s: %d %s", c.method, c.path, rec.Code, rec.Body)
		}
	}
	if l := a.Shares.List(""); len(l) != 1 || l[0].Note != "for B" {
		t.Errorf("links changed: %+v", l)
	}
	if !a.Share.Status().On {
		t.Error("sharing turned off")
	}
	if rec := do(sh, "GET", "/s/"+o.Token+"/index.html", ""); rec.Code != 200 {
		t.Errorf("link: %d", rec.Code)
	}
	if rec := do(app, "GET", "/api/share", "", "X-Owner", "no"); rec.Code != 200 { // the status stays open
		t.Errorf("status: %d", rec.Code)
	}
}

// A link serves what its page shows: an HTML or Markdown page may load any file of its version, photos go
// together, anything else is its entry alone (not a poster, notes or source files published with it). A page's
// own spelling of a name (case, Unicode form) finds the file as the files origin does; it can't reach others.
func TestShareServesWhatItShows(t *testing.T) {
	_, app, sh := newShareApp(t)
	pic := "データ.png" // NFC in the page, NFD as a Mac browser may upload it
	for _, c := range []struct {
		files    []string
		ok, gone []string
	}{
		{[]string{"clip.mp4", "poster.jpg", "notes.txt"}, []string{"clip.mp4", "CLIP.MP4"}, []string{"poster.jpg", "notes.txt", "Poster.JPG", "NOTES.TXT"}},
		{[]string{"doc.pdf", "secret.txt"}, []string{"doc.pdf"}, []string{"secret.txt", "Secret.txt"}},
		{[]string{"a.png", "notes.txt"}, []string{"a.png"}, []string{"notes.txt"}},
		{[]string{"a.png", "b.jpg", "notes.txt"}, []string{"a.png", "b.jpg", "B.JPG"}, []string{"notes.txt", "NOTES.txt"}},
		{[]string{"a.heic", "b.avif", "c.heif", "notes.txt"}, []string{"a.heic", "b.avif", "c.heif"}, []string{"notes.txt"}},
		{[]string{"index.html", "data.json", "js/app.js"}, []string{"index.html", "data.json", "js/app.js", "DATA.json", "JS/App.js"}, []string{"nope.json"}},
		{[]string{"a.md", norm.NFD.String(pic)}, []string{"a.md", pic}, nil},
	} {
		files := map[string]string{}
		for _, f := range c.files {
			files[f] = "x"
		}
		m := publish(t, app, "", files)
		p := "/s/" + makeShare(t, app, m.ID, `{"days":1}`).Token + "/"
		for _, f := range c.ok {
			if rec := do(sh, "GET", p+escapePath(f), ""); rec.Code != 200 || rec.Body.String() != "x" {
				t.Errorf("%v: %s: %d", c.files, f, rec.Code)
			}
		}
		for _, f := range c.gone {
			if rec := do(sh, "GET", p+escapePath(f), ""); rec.Code != 404 {
				t.Errorf("%v: %s served: %d", c.files, f, rec.Code)
			}
		}
	}
}

// A link asked for while the artifact is being deleted isn't made: it would outlive the artifact on disk.
func TestShareNotMadeWhileDeleting(t *testing.T) {
	a, app, _ := newShareApp(t)
	m := publish(t, app, "", map[string]string{"index.html": "x"})
	forget, code := a.Store.Deleted, make(chan int)
	a.Store.Deleted = func(id string, v int) error {
		err := forget(id, v)
		go func() { code <- do(app, "POST", "/api/artifacts/"+id+"/shares", `{"days":1}`, page...).Code }()
		time.Sleep(200 * time.Millisecond) // the delete is under way: links dropped, folder not yet moved
		return err
	}
	if err := a.Store.Delete(m.ID, 1); err != nil {
		t.Fatal(err)
	}
	if c := <-code; c != 404 {
		t.Errorf("made: %d", c)
	}
	if again, _ := LoadShares(a.Shares.file); len(again.List("")) != 0 {
		t.Errorf("on disk: %+v", again.List(""))
	}
}

// A delete happens in one step: one that can't happen keeps its links, and one that happened succeeds even if
// some of its files can't go yet (unlisted, and cleared at the next start).
func TestDeleteCommitsOnce(t *testing.T) {
	a, app, sh := newShareApp(t)
	t.Cleanup(func() {
		filepath.WalkDir(a.Store.Dir(), func(p string, d fs.DirEntry, _ error) error { os.Chmod(p, 0o755); return nil })
	})
	m := publish(t, app, "", map[string]string{"index.html": "<p>one", "sub/x.txt": "x"})
	publish(t, app, m.ID, map[string]string{"index.html": "<p>two"})
	o := makeShare(t, app, m.ID, `{"days":7}`)
	os.Mkdir(filepath.Join(a.Store.Dir(), ".trash"), 0o500) // nowhere to move it aside
	if rec := do(app, "DELETE", "/api/artifacts/"+m.ID+"?latest=2", ""); rec.Code < 400 {
		t.Fatalf("deleted: %d", rec.Code)
	}
	os.Chmod(filepath.Join(a.Store.Dir(), ".trash"), 0o755)
	if rec := do(sh, "GET", "/s/"+o.Token+"/", ""); rec.Code >= 400 {
		t.Errorf("a delete that didn't happen dropped the link: %d", rec.Code)
	}

	os.Chmod(filepath.Join(a.Store.Dir(), m.ID, "v1", "sub"), 0o500) // its file can't be removed
	if rec := do(app, "DELETE", "/api/artifacts/"+m.ID+"/versions/1", ""); rec.Code != 200 {
		t.Errorf("delete v1: %d %s", rec.Code, rec.Body)
	}
	os.Chmod(filepath.Join(a.Store.Dir(), m.ID, "v1", "sub"), 0o755)
	if _, err := store.NewStore(a.Store.Dir()); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(a.Store.Dir(), m.ID, "v1")); err == nil {
		t.Error("v1's files are still there after a restart")
	}
}

// The share node's error is shown to anyone on the tailnet: never with the home folder (named after the user).
func TestShareErrorNamesNoHome(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil {
		t.Skip(err)
	}
	n := &ShareNode{Settings: &store.SettingsFile{Path: filepath.Join(t.TempDir(), "s.json")},
		Listen: func(context.Context, func(string, string)) (net.Listener, string, func(), error) {
			return nil, "", nil, errors.New("tsnet: mkdir " + home + "/state: permission denied")
		}}
	n.Set(true)
	defer n.Set(false)
	for i := 0; n.Status().State != "error"; i++ {
		if i > 200 {
			t.Fatalf("never failed: %+v", n.Status())
		}
		time.Sleep(10 * time.Millisecond)
	}
	if e := n.Status().Error; strings.Contains(e, home) || !strings.Contains(e, "~/state") {
		t.Errorf("error: %s", e)
	}
}

// Revoking a link or turning sharing off happens even if the disk can't be written (fails closed), and the
// app is told it would come back at the next start.
func TestShareOffFailsClosed(t *testing.T) {
	a, app, sh := newShareApp(t)
	m := publish(t, app, "", map[string]string{"index.html": "<p>one"})
	o := makeShare(t, app, m.ID, `{"days":7}`)
	a.Shares.file = filepath.Join(t.TempDir(), "gone", "shares.json") // can't be written
	if rec := do(app, "DELETE", "/api/shares/"+o.Token, ""); rec.Code != 500 || !strings.Contains(rec.Body.String(), "再起動") {
		t.Errorf("revoke: %d %s", rec.Code, rec.Body)
	}
	if rec := do(sh, "GET", "/s/"+o.Token+"/index.html", ""); rec.Code != 404 {
		t.Errorf("revoked link: %d", rec.Code)
	}
	if rec := do(app, "DELETE", "/api/shares/"+o.Token, ""); rec.Code != 500 {
		t.Errorf("again, still not saved: %d", rec.Code)
	}

	n := &ShareNode{Settings: &store.SettingsFile{Path: filepath.Join(t.TempDir(), "s.json")}, Handler: func(string) http.Handler { return http.NotFoundHandler() },
		Listen: func(context.Context, func(string, string)) (net.Listener, string, func(), error) {
			ln, err := net.Listen("tcp", "127.0.0.1:0")
			return ln, "http://x", func() { ln.Close() }, err
		}}
	a.Share = n
	if err := n.Set(true); err != nil {
		t.Fatal(err)
	}
	n.Settings.Path = filepath.Join(t.TempDir(), "gone", "s.json")
	if rec := do(app, "POST", "/api/share", `{"on":false}`, page...); rec.Code != 500 || !strings.Contains(rec.Body.String(), "再起動") {
		t.Errorf("off: %d %s", rec.Code, rec.Body)
	}
	if st := n.Status(); st.On || st.State != "off" {
		t.Errorf("still on: %+v", st)
	}
	if rec := do(app, "POST", "/api/share", `{"on":true}`, page...); rec.Code != 500 || n.Status().On {
		t.Errorf("on without saving: %d %+v", rec.Code, n.Status())
	}
}

// A revoke that couldn't be saved is saved when it's tried again, and deleting the artifact fails until it is:
// the link must not stay on the disk, to come back at the next start (with the artifact, from a backup).
func TestRevokeNotSavedIsSavedLater(t *testing.T) {
	a, app, _ := newShareApp(t)
	block := func() { os.Mkdir(a.Shares.file+".tmp", 0o700) } // the write fails
	unblock := func() { os.Remove(a.Shares.file + ".tmp") }
	onDisk := func(token string) bool {
		again, _ := LoadShares(a.Shares.file)
		_, ok := again.Find(token)
		return ok
	}

	m1 := publish(t, app, "", map[string]string{"index.html": "<p>one"})
	o1 := makeShare(t, app, m1.ID, `{"days":7}`)
	block()
	for range 2 {
		if rec := do(app, "DELETE", "/api/shares/"+o1.Token, ""); rec.Code != 500 {
			t.Errorf("revoke, not saved: %d", rec.Code)
		}
	}
	unblock()
	if rec := do(app, "DELETE", "/api/shares/"+o1.Token, ""); rec.Code != 204 || onDisk(o1.Token) {
		t.Errorf("revoke again, saved: %d, still on disk %v", rec.Code, onDisk(o1.Token))
	}

	m2 := publish(t, app, "", map[string]string{"index.html": "<p>two"})
	o2 := makeShare(t, app, m2.ID, `{"days":7}`)
	block()
	do(app, "DELETE", "/api/shares/"+o2.Token, "")
	if rec := do(app, "DELETE", "/api/artifacts/"+m2.ID+"?latest=1", ""); rec.Code < 400 {
		t.Errorf("deleted with its revoked link still on disk: %d", rec.Code)
	}
	if _, err := a.Store.Get(m2.ID); err != nil {
		t.Errorf("gone: %v", err)
	}
	unblock()
	if rec := do(app, "DELETE", "/api/artifacts/"+m2.ID+"?latest=1", ""); rec.Code != 204 || onDisk(o2.Token) {
		t.Errorf("delete: %d, link still on disk %v", rec.Code, onDisk(o2.Token))
	}
}

// testShareNode is a share node with its settings in file, serving "hi" on localhost.
func testShareNode(file string) *ShareNode {
	return &ShareNode{Settings: &store.SettingsFile{Path: file},
		Handler: func(string) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("hi")) })
		},
		Listen: func(context.Context, func(string, string)) (net.Listener, string, func(), error) {
			ln, err := net.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				return nil, "", nil, err
			}
			return ln, "http://" + ln.Addr().String(), func() { ln.Close() }, nil
		}}
}

// Sharing saved as on starts again at the next start, even when the settings can't be written (they aren't
// then). Settings that can't be read are logged and shown in the status, not silently taken as off.
func TestShareResumes(t *testing.T) {
	file := filepath.Join(t.TempDir(), ".settings.json")
	os.WriteFile(file, []byte(`{"share":true}`), 0o600)
	os.Mkdir(file+".tmp", 0o700) // writing them fails
	n := testShareNode(file)
	n.Resume()
	defer n.Set(false)
	for start := time.Now(); n.Status().State != "on"; time.Sleep(10 * time.Millisecond) {
		if time.Since(start) > 2*time.Second {
			t.Fatalf("not on: %+v", n.Status())
		}
	}

	os.Remove(file)
	os.Mkdir(file, 0o700) // can't be read
	buf := captureLog(t)
	n = testShareNode(file)
	n.Resume()
	if st := n.Status(); st.State != "unreadable" || !strings.Contains(buf.String(), "share: ") {
		t.Errorf("unreadable: %+v, log: %s", st, buf)
	}
}

// A revoke written but not synced (a power loss may bring the old file back) stays pending: the next change
// writes the list again, even one with nothing to drop.
func TestRevokeNotSyncedIsWrittenAgain(t *testing.T) {
	a, app, _ := newShareApp(t)
	m := publish(t, app, "", map[string]string{"index.html": "<p>one"})
	o := makeShare(t, app, m.ID, `{"days":7}`)
	// The data folder can't be read, so its sync fails (store's syncDir opens it); files are still written into it
	dir := a.Store.Dir()
	fi, err := os.Stat(dir)
	if err != nil {
		t.Fatal(err)
	}
	stop := func() { os.Chmod(dir, fi.Mode().Perm()) }
	t.Cleanup(stop)
	if err := os.Chmod(dir, 0o300); err != nil {
		t.Fatal(err)
	}
	buf := captureLog(t)
	if rec := do(app, "DELETE", "/api/shares/"+o.Token, ""); rec.Code != 204 || !a.Shares.dirty || !strings.Contains(buf.String(), "sync .shares.json") {
		t.Errorf("revoke, not synced: %d, dirty %v, log %q", rec.Code, a.Shares.dirty, buf.String())
	}
	stop()
	if err := a.Shares.Forget("ffffffffffff", 0); err != nil || a.Shares.dirty {
		t.Errorf("written again: %v, dirty %v", err, a.Shares.dirty)
	}
}

// More at once than a link has slots wait for one: a picture refused isn't asked for again by a browser. Not for
// long, not without end, and not in the way of another link's
func TestShareWaitsForASlot(t *testing.T) {
	defer func(d time.Duration) { shareWait = d }(shareWait)
	a, app, _ := newShareApp(t)
	m := publish(t, app, "", map[string]string{"a.txt": "x"})
	o, other := makeShare(t, app, m.ID, `{"days":7}`), makeShare(t, app, m.ID, `{"days":7}`)
	block, held := make(chan struct{}), sync.WaitGroup{}
	full := func(wait time.Duration) http.Handler { // a handler whose link has every slot taken
		shareWait = wait
		h := a.ShareHandler(shareBase)
		for range shareSlotsPer {
			held.Go(func() {
				h.ServeHTTP(stuckWriter{httptest.NewRecorder(), block}, httptest.NewRequest("GET", "/s/"+o.Token+"/a.txt", nil))
			})
		}
		time.Sleep(100 * time.Millisecond)
		return h
	}
	if rec := do(full(50*time.Millisecond), "GET", "/s/"+o.Token+"/a.txt", ""); rec.Code != 503 {
		t.Errorf("waited for good: %d", rec.Code)
	}
	h := full(20 * time.Second)
	codes := make(chan int, 2*shareQueuePer)
	for range 2 * shareQueuePer {
		go func() { codes <- do(h, "GET", "/s/"+o.Token+"/a.txt", "").Code }()
	}
	for range shareQueuePer + shareSlotsPer { // those past the queue, at once
		if c := <-codes; c != 503 {
			t.Fatalf("past the queue: %d", c)
		}
	}
	if rec := do(h, "GET", "/s/"+other.Token+"/a.txt", ""); rec.Code != 200 {
		t.Errorf("another link's: %d", rec.Code)
	}
	close(block)
	held.Wait()
	for range shareQueuePer - shareSlotsPer {
		if c := <-codes; c != 200 {
			t.Errorf("after a wait: %d", c)
		}
	}
	a.Shares.Remove(o.Token)
	if rec := do(h, "GET", "/s/"+o.Token+"/a.txt", ""); rec.Code != 404 {
		t.Errorf("revoked: %d", rec.Code)
	}
}

// A link revoked while a request waits for its slot shows nothing
func TestShareRevokedWhileWaiting(t *testing.T) {
	a, app, _ := newShareApp(t)
	m := publish(t, app, "", map[string]string{"a.txt": "x"})
	o := makeShare(t, app, m.ID, `{"days":7}`)
	h := a.ShareHandler(shareBase)
	block := make(chan struct{})
	for range shareSlotsPer {
		go h.ServeHTTP(stuckWriter{httptest.NewRecorder(), block}, httptest.NewRequest("GET", "/s/"+o.Token+"/a.txt", nil))
	}
	time.Sleep(100 * time.Millisecond)
	code := make(chan int)
	go func() { code <- do(h, "GET", "/s/"+o.Token+"/a.txt", "").Code }()
	time.Sleep(100 * time.Millisecond)
	a.Shares.Remove(o.Token)
	close(block)
	if c := <-code; c != 404 {
		t.Errorf("%d", c)
	}
}

// Those who read links don't take the owner's turns at drawing Markdown and boards, nor mark its files slow
func TestShareDrawsApart(t *testing.T) {
	defer func(d time.Duration) { mdWait = d }(mdWait)
	a, app, _ := newShareApp(t)
	files := a.FilesHandler()
	m := publish(t, app, "", map[string]string{"a.md": "# Fine", "b.canvas": `{"nodes":[{"id":"n","type":"text","x":0,"y":0,"width":9,"height":9,"text":"hello"}],"edges":[]}`})
	o := makeShare(t, app, m.ID, `{"days":7}`)
	get := func(h http.Handler, at, host string) string {
		r := httptest.NewRequest("GET", at, nil)
		r.Host = host
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, r)
		return rec.Body.String()
	}
	own := func(f string) string { return get(files, "/"+m.ID+"/v1/"+f+"?render", "example.com:8081") }
	shared := func(f string) string {
		return get(a.ShareHandler(shareBase), "/s/"+o.Token+"/"+f+"?render", "example.com:8082")
	}
	drawn := func(f, s string) bool {
		return strings.Contains(s, map[string]string{"a.md": `<h1 id="fine">`, "b.canvas": "<div"}[f])
	}
	for _, f := range []string{"a.md", "b.canvas"} {
		if !drawn(f, own(f)) || !drawn(f, shared(f)) {
			t.Fatalf("%s isn't drawn: %.300s", f, shared(f))
		}
	}
	mdWait = 300 * time.Millisecond
	for _, s := range []chan struct{}{mdPublic, boardPublic} {
		for range cap(s) {
			s <- struct{}{}
		}
	}
	defer func() {
		for _, s := range []chan struct{}{mdPublic, boardPublic} {
			for range cap(s) {
				<-s
			}
		}
	}()
	mdWait = 5 * time.Second
	for _, f := range []string{"a.md", "b.canvas"} {
		if !drawn(f, own(f)) {
			t.Errorf("%s: the links' readers keep the owner's waiting", f)
		}
	}
	mdWait = 50 * time.Millisecond
	for _, f := range []string{"a.md", "b.canvas"} {
		if drawn(f, shared(f)) {
			t.Errorf("%s: a link's reader took the owner's turn", f)
		}
	}
	p := filepath.Join(a.Store.Dir(), m.ID, "v1", "a.md")
	slow("public " + p)
	defer mdSlow.Delete("public " + p)
	mdWait = 5 * time.Second
	if !drawn("a.md", own("a.md")) {
		t.Error("slow for a link's readers: slow for the owner")
	}
}
