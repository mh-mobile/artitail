package server

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"artitail/internal/store"
)

// A board is drawn without scripts: everything it says is text, a link only http(s), a file only one of its version
// (an image as an image), and a color only a color. The artifact's entry is the board, not an image it shows.
func TestBoardRender(t *testing.T) {
	_, app, files := newTestApp(t)
	board := `{"nodes":[
	 {"id":"g","type":"group","x":-100,"y":-100,"width":900,"height":600,"label":"<i>grp</i>","color":"6"},
	 {"id":"t","type":"text","x":0,"y":0,"width":250,"height":100.5,"text":"<script>alert(1)</script>\n**b**","color":"#ff0000","extra":{"kept":1}},
	 {"id":"p","type":"file","x":300,"y":0,"width":200,"height":200,"file":"pic.png"},
	 {"id":"up","type":"file","x":300,"y":300,"width":200,"height":50,"file":"../x.png"},
	 {"id":"abs","type":"file","x":300,"y":400,"width":200,"height":50,"file":"/etc/passwd"},
	 {"id":"js","type":"file","x":0,"y":400,"width":200,"height":50,"file":"javascript:alert(1)"},
	 {"id":"l","type":"link","x":0,"y":200,"width":250,"height":60,"url":"javascript:alert(1)"},
	 {"id":"l2","type":"link","x":0,"y":300,"width":250,"height":60,"url":"https://example.org/?a=\"><x"},
	 {"id":"s","type":"sticky","x":600,"y":0,"width":100,"height":100}],
	"edges":[{"id":"e","fromNode":"t","toNode":"p","label":"<b>go</b>","color":"2"},{"id":"gone","fromNode":"t","toNode":"nowhere"}]}`
	body, ct := multipartBody(t, nil, map[string]string{"pic.png": "\x89PNG", "b.canvas": board, "sub/c.canvas": board, "index.html": "<p>x", "n.md": "[b](b.canvas)"})
	m := publishOK(t, app, body, ct)
	if m.Entry != "b.canvas" {
		t.Errorf("entry %q: the board, not the page or the image it shows", m.Entry)
	}
	get := func(p string) *httptest.ResponseRecorder {
		rr := httptest.NewRecorder()
		req := httptest.NewRequest("GET", p, nil)
		req.Host = "example.com:8081"
		files.ServeHTTP(rr, req)
		return rr
	}
	rr := get("/" + m.ID + "/v1/b.canvas?render")
	h, csp := rr.Body.String(), rr.Header().Get("Content-Security-Policy")
	if rr.Code != 200 || !strings.HasPrefix(rr.Header().Get("Content-Type"), "text/html") || strings.Contains(csp, "allow-scripts") ||
		!strings.Contains(csp, "default-src 'none'") || !strings.Contains(csp, "img-src http://example.com:8081 data:") {
		t.Fatalf("%d %q %q", rr.Code, rr.Header().Get("Content-Type"), csp)
	}
	for _, want := range []string{
		`&lt;script&gt;alert(1)&lt;/script&gt;`, `&lt;i&gt;grp&lt;/i&gt;`, `&lt;b&gt;go&lt;/b&gt;`,
		`src="./pic.png"`, `href="./javascript:alert%281%29"`, `href="https://example.org/?a=&#34;&gt;&lt;x"`,
		`--c:#ff0000`, `--c:#8b5cf6`, `stroke="#f76b15"`, `<main class="b"`,
	} {
		if !strings.Contains(h, want) {
			t.Errorf("the page lacks %s", want)
		}
	}
	for _, not := range []string{"<script", `href="javascript:`, `x.png"`, `/etc/passwd"`, "<i>", "<b>go"} {
		if strings.Contains(h, not) {
			t.Errorf("the page has %s", not)
		}
	}
	if n := strings.Count(h, "<path d=\"M"); n != 2 { // the edge and its arrow; not the one to a node that isn't there
		t.Errorf("%d paths", n)
	}
	// In a folder, its files are found from the version's top; an escaped slash is no folder to the browser
	if h := get("/" + m.ID + "/v1/sub/c.canvas?render").Body.String(); !strings.Contains(h, `src=".././pic.png"`) {
		t.Errorf("a board in a folder: %s", h)
	}
	if h := get("/" + m.ID + "/v1/sub%2Fc.canvas?render").Body.String(); !strings.Contains(h, `src="./pic.png"`) {
		t.Errorf("a board by an escaped slash: %s", h)
	}
	// Markdown's links to a board open it drawn, as to other notes
	if h := get("/" + m.ID + "/v1/n.md?render").Body.String(); !strings.Contains(h, `href="b.canvas?render"`) {
		t.Errorf("a note's link to a board: %s", h)
	}
	// As it is, without ?render: its JSON, not a page
	if rr := get("/" + m.ID + "/v1/b.canvas"); !strings.HasPrefix(rr.Header().Get("Content-Type"), "application/json") {
		t.Errorf("raw: %q", rr.Header().Get("Content-Type"))
	}
}

// A color that isn't one never reaches the page, even from a board that wasn't checked on the way in
// While boards are drawn for mdWait, one more shows its source: each drawing reads up to 2 MB.
func TestBoardSlot(t *testing.T) {
	_, app, files := newTestApp(t)
	body, ct := multipartBody(t, nil, map[string]string{"b.canvas": `{"nodes":[{"id":"a","type":"text","x":0,"y":0,"width":9,"height":9,"text":"hi"}]}`})
	m := publishOK(t, app, body, ct)
	get := func() string {
		rr := httptest.NewRecorder()
		files.ServeHTTP(rr, httptest.NewRequest("GET", "/"+m.ID+"/v1/b.canvas?render", nil))
		return rr.Body.String()
	}
	if b := get(); !strings.Contains(b, `<main class="b"`) {
		t.Fatalf("not drawn: %.200s", b)
	}
	for range cap(boardSlot) {
		boardSlot <- struct{}{}
	}
	defer func() {
		for range cap(boardSlot) {
			<-boardSlot
		}
	}()
	defer func(w time.Duration) { mdWait = w }(mdWait)
	mdWait = 50 * time.Millisecond
	if b := get(); !strings.Contains(b, "<pre>{&#34;nodes&#34;") || strings.Contains(b, `<main class="b"`) {
		t.Errorf("no slot, yet drawn: %.200s", b)
	}
}

func TestBoardPageColor(t *testing.T) {
	h := string(boardPage(&store.Board{Nodes: []store.BoardNode{{ID: "a", Type: "text", Width: 1, Height: 1, Color: "red;background:url(//x)"}, {ID: "b", Width: 1, Height: 1}},
		Edges: []store.BoardEdge{{ID: "e", FromNode: "a", ToNode: "b", Color: `"/><script>`}}}, "t", ""))
	if strings.Contains(h, "url(") || strings.Contains(h, "<script") || !strings.Contains(h, `stroke="var(--edge)"`) {
		t.Errorf("%s", h)
	}
}

// One that can't be drawn is refused on the way in, saying why: from the page, curl, publish_artifact and
// patch_artifact. What may change between tools (unknown keys and types, numbers with fractions, an edge to a
// node not there) is let through.
func TestBoardRefused(t *testing.T) {
	a, app, files := newTestApp(t)
	nodes := func(n int) string {
		var s []string
		for i := range n {
			s = append(s, `{"id":"n`+string(rune('a'+i%26))+strings.Repeat("x", i/26)+`","type":"text","x":0,"y":0,"width":1,"height":1}`)
		}
		return `{"nodes":[` + strings.Join(s, ",") + `]}`
	}
	for _, bad := range []string{
		`not json`, `[]`, `{"nodes":{}}`, `{"nodes":[{"type":"text","x":0,"y":0,"width":1,"height":1}]}`,
		`{"nodes":[{"id":"a","x":0,"y":0,"width":1,"height":1},{"id":"a","x":0,"y":0,"width":1,"height":1}]}`,
		`{"nodes":[{"id":"a","x":0,"y":0,"width":0,"height":1}]}`, `{"nodes":[{"id":"a","x":1e300,"y":0,"width":1,"height":1}]}`,
		`{"nodes":[{"id":"a","x":0,"y":0,"width":1,"height":"1"}]}`,
		`{"nodes":[{"id":"a","x":0,"y":0,"width":1,"height":1,"color":"red;background:url(//x)"}]}`,
		`{"nodes":[{"id":"a","x":0,"y":0,"width":1,"height":1,"color":"#fff"}]}`, `null`, `{"NODES":[]}`,
		`{"nodes":[{"ID":"a","x":0,"y":0,"width":1,"height":1}]}`, `{"nodes":[{"id":"a","x":0,"y":0,"Width":1,"height":1}]}`,
		`{"edges":[{"id":"e","fromNode":"a","ToNode":"b"}]}`, "{\"nodes\":[{\"id\":\"\xff\",\"x\":0,\"y\":0,\"width\":1,\"height\":1}]}",
		`{"edges":[{"fromNode":"a","toNode":"b"}]}`, `{"edges":[{"id":"e","fromNode":"a","toNode":"b","color":"#12345"}]}`,
		nodes(2001), `{` + strings.Repeat(" ", store.BoardMax) + `}`,
		`{"nodes":[{"id":"` + strings.Repeat("x", 5000) + `","x":0,"y":0,"width":1,"height":1,"color":"red"}]}`,
		// read otherwise by the app (a key's first value, not its last), or not at all
		`{"nodes":[],"nodes":[{"id":"a","x":0,"y":0,"width":1,"height":1}]}`,
		`{"nodes":[{"id":"a","id":"b","x":0,"y":0,"width":1,"height":1}]}`,
		`{"nodes":[{"id":"a","x":0,"y":0,"width":1,"height":1,"mine":{"k":1,"\u006b":2}}]}`,
		`{"nodes":[{"id":"a","x":0,"y":0,"width":1,"height":1,"text":"\ud83d"}]}`,
		`{"nodes":[{"id":"a","x":0,"y":0,"width":1,"height":1,"text":"\ude00"}]}`,
		`{"nodes":[{"id":"a","x":0,"y":0,"width":1,"height":1,"text":"\ud83d\u0041"}]}`,
		`{"nodes":[{"id":"a","x":0,"y":0,"width":1,"height":1,"mine":1e400}]}`,
		`{"x":` + strings.Repeat("[", 65) + strings.Repeat("]", 65) + `}`,
		`{"nodes":[{"id":"a","x":0,"y":0,"width":1,"height":1` + func() (s string) {
			for i := range 300 {
				s += fmt.Sprintf(`,"k%d":0`, i)
			}
			return
		}() + `}]}`,
	} {
		body, ct := multipartBody(t, nil, map[string]string{"b.canvas": bad})
		rec := post(app, body, ct, "Accept-Language", "ja")
		if rec.Code != 400 || !strings.HasPrefix(rec.Body.String(), "ボード: ") || len(bad) > store.BoardMax && !strings.Contains(rec.Body.String(), "大きすぎます") ||
			len(rec.Body.String()) > 300 { // an id cut short: not all of it in the answer and the log
			t.Errorf("%.60s: %d %s", bad, rec.Code, rec.Body)
		}
	}
	for _, ok := range []string{`{}`, `{"nodes":[],"edges":[]}`, nodes(2000), `{"x":` + strings.Repeat("[", 63) + strings.Repeat("]", 63) + `}`,
		`{"nodes":[{"id":"a","x":0,"y":0,"width":1,"height":1,"text":"\\ud83d \ud83d\ude00"}]}`, // a backslash, then a pair
		`{"nodes":[{"id":"a","type":"sticky","x":0.5,"y":-3.25,"width":1.5,"height":1,"mine":[1]}],"edges":[{"id":"e","fromNode":"a","toNode":"z"}],"x":1}`} {
		body, ct := multipartBody(t, nil, map[string]string{"b.canvas": ok})
		publishOK(t, app, body, ct)
	}

	cs := mcpClient(t, a)
	text, isErr := call(t, cs, "publish_artifact", map[string]any{"title": "b", "project": "", "files": []map[string]any{{"path": "b.canvas", "content": `{"nodes":[{"id":"a"}]}`}}})
	if !isErr || !strings.Contains(text, "board: node \"a\"") {
		t.Errorf("publish_artifact: %v %s", isErr, text)
	}
	text, isErr = call(t, cs, "publish_artifact", map[string]any{"title": "b", "project": "", "files": []map[string]any{{"path": "b.canvas", "content": nodes(1)}}})
	var out PublishOut
	if json.Unmarshal([]byte(text), &out); isErr || out.ID == "" {
		t.Fatalf("publish_artifact: %s", text)
	}
	if text, isErr = call(t, cs, "patch_artifact", map[string]any{"id": out.ID, "edits": []map[string]any{{"old": `"width":1`, "new": `"width":-1`}}}); !isErr || !strings.Contains(text, "board:") {
		t.Errorf("patch_artifact: %v %s", isErr, text)
	}

	// One kept from before boards were checked shows its source, not an error or a broken page
	os.WriteFile(filepath.Join(a.Store.Dir(), out.ID, "v1", "b.canvas"), []byte(`{"nodes":[{"id":"<x>"}]}`), 0o600)
	rr := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/"+out.ID+"/v1/b.canvas?render", nil)
	req.Host = "example.com:8081"
	files.ServeHTTP(rr, req)
	if h := rr.Body.String(); rr.Code != 200 || !strings.Contains(h, "&lt;x&gt;") || strings.Contains(h, `<main class="b"`) || !strings.Contains(rr.Header().Get("Content-Security-Policy"), "sandbox;") {
		t.Errorf("a board that can't be drawn: %d %s", rr.Code, h)
	}
}

// A share link to a board opens it drawn, with its images (files of its version) and nothing else
func TestShareBoard(t *testing.T) {
	_, app, sh := newShareApp(t)
	board := `{"nodes":[{"id":"p","type":"file","x":0,"y":0,"width":100,"height":100,"file":"pic.png"}]}`
	m := publish(t, app, "", map[string]string{"b.canvas": board, "pic.png": "x", "notes.txt": "x"})
	other := publish(t, app, "", map[string]string{"o.png": "x"})
	p := "/s/" + makeShare(t, app, m.ID, `{"days":1}`).Token + "/"
	if rec := do(sh, "GET", p, ""); rec.Code != 302 || rec.Header().Get("Location") != p+"b.canvas?render" {
		t.Fatalf("%d %s", rec.Code, rec.Header().Get("Location"))
	}
	rec := do(sh, "GET", p+"b.canvas?render", "")
	if h, csp := rec.Body.String(), rec.Header().Get("Content-Security-Policy"); rec.Code != 200 || !strings.Contains(h, `src="./pic.png"`) ||
		csp != "sandbox allow-popups allow-popups-to-escape-sandbox; default-src 'none'; style-src 'unsafe-inline'; img-src "+shareBase+" data:" {
		t.Errorf("%d %q %s", rec.Code, csp, h)
	}
	for f, want := range map[string]int{"pic.png": 200, "notes.txt": 200, "../" + other.ID + "/v1/o.png": 404, "o.png": 404} {
		if rec := do(sh, "GET", p+f, ""); rec.Code != want {
			t.Errorf("%s: %d, want %d", f, rec.Code, want)
		}
	}
}
