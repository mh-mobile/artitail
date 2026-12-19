package server

import (
	"encoding/json"
	"strings"
	"testing"

	"artitail/internal/store"
)

// Words in a page's text and a Markdown file are found, any case; not in a script or a style, not of an older
// version, not in a file of another kind. MCP's in_files adds them to query's own matches.
func TestTextSearch(t *testing.T) {
	a, app, _ := newTestApp(t)
	pub := func(fields, files map[string]string) string {
		b, ct := multipartBody(t, fields, files)
		return publishOK(t, app, b, ct).ID
	}
	page := pub(map[string]string{"title": "page"}, map[string]string{"index.html": "<style>.Kumquat{}</style><script>let kumquat</script><p>Tailscale は &lt;Kumquat&gt; を使う</p>"})
	md := pub(map[string]string{"title": "notes"}, map[string]string{"a.md": "# x\n\nthe KUMQUAT plan", "b.bin": "kumquat"})
	old := pub(map[string]string{"title": "old"}, map[string]string{"a.md": "kumquat"})
	pub(map[string]string{"id": old}, map[string]string{"a.md": "gone"})
	pub(map[string]string{"title": "kumquat in the title"}, map[string]string{"a.md": "x"})
	search := func(q string) (out struct {
		Hits map[string]textHit `json:"hits"`
	}) {
		rec := do(app, "GET", "/api/search?q="+q, "")
		json.Unmarshal(rec.Body.Bytes(), &out)
		return
	}
	got := search("kumquat").Hits
	if len(got) != 2 || !strings.HasSuffix(got[page].Text, "は <Kumquat> を使う") || got[md].File != "a.md" || !strings.Contains(got[md].Text, "KUMQUAT plan") {
		t.Errorf("%+v", got)
	}
	if got := search("x").Hits; len(got) != 0 { // one character: not searched
		t.Errorf("one character: %+v", got)
	}
	if got := search("let+kumquat").Hits; len(got) != 0 {
		t.Errorf("in a script: %+v", got)
	}
	cs := mcpClient(t, a)
	text, isErr := call(t, cs, "list_artifacts", map[string]any{"query": "kumquat", "in_files": true})
	var out ListOut
	if json.Unmarshal([]byte(text), &out); isErr || out.Total != 3 || out.InFiles[md].File != "a.md" || len(out.InFiles) != 2 {
		t.Errorf("MCP: %s", text)
	}
	long := strings.Repeat("y", searchQueryMax-len("kumquat")) // the text holds it, but past the cap it isn't looked for
	pub(map[string]string{"title": "long"}, map[string]string{"a.md": long + "kumquat" + long})
	if got := search(long + "kumquat").Hits; len(got) != 1 {
		t.Errorf("at the cap: %+v", got)
	}
	if got := search(long + "kumquaty").Hits; len(got) != 0 {
		t.Errorf("past the cap: %+v", got)
	}
}

// A page's text is found past megabytes of its scripts and pictures, and across the tags inside a sentence; a
// script is never found, one not closed (a file cut short) neither. Markdown too is searched as it is read.
func TestTextSearchAsRead(t *testing.T) {
	a, app, _ := newTestApp(t)
	script := "<script>const loquat = 1;" + strings.Repeat("let x = 'aaaa';", 60<<10) // 900 KB
	html := publish(t, app, "", map[string]string{"index.html": script + "</script><a title='1 > 2 quince'><img src='data:image/png;base64," + strings.Repeat("A", 600<<10) +
		`'></a><p>Tail<b>sca</b>le の<strong>東</strong>京<ruby>都<rt>と</rt></ruby>庁、長い文の途
	中で折り返す</p><p>End</p><p>Start</p><!-- medlar > medlar -->`}).ID
	publish(t, app, "", map[string]string{"index.html": "<p>x</p>" + script})
	md := publish(t, app, "", map[string]string{"a.md": "**認証**の`設定`は[手順書](https://example.com/x)を見る。2*3*4 snake_case"}).ID
	for q, want := range map[string]string{"tailscale": html, "東京都庁": html, "途中で折り返す": html, "end start": html, "endstart": "", "loquat": "", "quince": "", "medlar": "",
		"認証の設定は手順書を見る": md, "2*3*4": md, "**認証**": md, "example.com/x": md, "snake_case": md} {
		hits, partial, err := a.textHits(t.Context(), mustList(t, a), q)
		n := 1
		if want == "" {
			n = 0
		}
		if _, ok := hits[want]; err != nil || partial || len(hits) != n || ok != (want != "") {
			t.Errorf("%s: %+v (want %q), partial %v, %v", q, hits, want, partial, err)
		}
	}
	// Longer than is read of a file: said, not passed for a whole search
	publish(t, app, "", map[string]string{"big.txt": strings.Repeat("y", searchFileMax) + " medlar"})
	if hits, partial, _ := a.textHits(t.Context(), mustList(t, a), "medlar"); len(hits) != 0 || !partial {
		t.Errorf("cut: %+v partial %v", hits, partial)
	}
}

func mustList(t *testing.T, a *App) []*store.Meta {
	t.Helper()
	l, err := a.Store.List("", "", "")
	if err != nil {
		t.Fatal(err)
	}
	return l
}
