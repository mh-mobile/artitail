package server

import (
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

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
		Hits    map[string]textHit `json:"hits"`
		Partial bool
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
	if got := search(long + "kumquaty"); len(got.Hits) != 0 || !got.Partial {
		t.Errorf("past the cap, not told: %+v", got)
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
	md := publish(t, app, "", map[string]string{"a.md": "**認証**の`設定`は[手順書](https://example.com/x)を見る。2*3*4 snake_case ~/x _斜_体 [第一章](https://example.com/a_(b) \"t\")と[付録][ref]。\n"}).ID
	for q, want := range map[string]string{"tailscale": html, "東京都庁": html, "途中で折り返す": html, "、長い文の": html, "end start": html, "endstart": "", "loquat": "", "quince": "", "medlar": "",
		"認証の設定は手順書を見る": md, "2*3*4": md, "**認証**": md, "example.com/x": md, "snake_case": md, "~/x": md, "第一章と付録。": md} {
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

// An artifact's meta.json isn't read again for each of its files (thousands of them, by thousands of files listed, took
// all of searchTime, and older artifacts weren't found).
func TestSearchReadsMetaOnce(t *testing.T) {
	a, app, _ := newTestApp(t)
	m := publish(t, app, "", map[string]string{"a.md": "x", "b.md": "medlar"})
	list := mustList(t, a)
	if err := os.Remove(filepath.Join(a.Store.Dir(), m.ID, "meta.json")); err != nil {
		t.Fatal(err)
	}
	if hits, _, err := a.textHits(t.Context(), list, "medlar"); err != nil || hits[m.ID].File != "b.md" {
		t.Errorf("%+v %v", hits, err)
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

// What a browser reads and the text search did not: labels side by side, a page with a bad byte or an empty
// <style/> in a picture; and what it doesn't read.
func TestPageWords(t *testing.T) {
	a, app, _ := newTestApp(t)
	pages := map[string]string{
		"home about":     `<a>Home</a><a>About</a>`,
		"foo.bar":        `<span>foo</span><span>.bar</span>`,
		"よみがな":           `<ruby>字<rt>よみがな</rt></ruby>`,
		"after the mark": strings.Repeat("a ", 400<<10) + "\xff<p>after the mark",
		"after a style":  `<svg><style/><script/></svg><p>after a style`,
		"しかし、今日は":        "<p>しかし、\n  今日は",
		"に「引用」を":         "<p>に\n「引用」\nを",
	}
	for q, body := range pages {
		id := publish(t, app, "", map[string]string{"index.html": body}).ID
		if hits, _, err := a.textHits(t.Context(), mustList(t, a), q); err != nil || hits[id].File == "" {
			t.Errorf("%s: %+v %v", q, hits, err)
		}
	}
	publish(t, app, "", map[string]string{"index.html": `<svg><title/></svg><script>let medlar</script><noscript><img src="https://medlar.example"></noscript><iframe><b>medlar</b></iframe><svg><title>x`})
	if hits, _, _ := a.textHits(t.Context(), mustList(t, a), "medlar"); len(hits) != 0 {
		t.Errorf("not read on the page: %+v", hits)
	}
}

// Files made to be slow aren't: the time to read one grows with its size only.
func TestSearchHostile(t *testing.T) {
	const n = 1 << 20
	q := queryRE(strings.Repeat("か", searchQueryMax))
	for _, unit := range []string{"](*", "][", "](", "[", "]", "_", "_a", "*", "~", "<", "<a ", "<svg>", "<svg><style/>", "<title>", "</", "<!--", "&", "か "} {
		x := strings.Repeat(unit, n/len(unit))
		for _, f := range []string{"a.md", "a.html"} {
			start := time.Now()
			for _, read := range readings(f, []byte(x)) {
				q.FindStringIndex(store.Spaces.ReplaceAllString(read(t.Context()), " "))
			}
			if d := time.Since(start); d > 20*time.Second {
				t.Errorf("%s of %q: %v", f, unit, d)
			}
		}
	}
}

// A few long files don't use up what is read of the others, older ones.
func TestSearchLongFilesLeaveRoom(t *testing.T) {
	a, app, _ := newTestApp(t)
	defer func(m, l int) { searchMax, searchLong = m, l }(searchMax, searchLong)
	searchMax, searchLong = 2<<20, 1<<20
	old := publish(t, app, "", map[string]string{"a.md": "medlar"}).ID
	for range 3 {
		publish(t, app, "", map[string]string{"a.txt": strings.Repeat("x ", 1<<20)})
	}
	if hits, partial, _ := a.textHits(t.Context(), mustList(t, a), "medlar"); hits[old].File == "" || !partial {
		t.Errorf("%+v partial %v", hits, partial)
	}
	for q, want := range map[string]bool{"medlar": true, "%23medlar": false} { // told by the list's search too (a tag's reads no file)
		if got := strings.Contains(do(app, "GET", "/api/artifacts?limit=5&q="+q, "").Body.String(), `"partial":true`); got != want {
			t.Errorf("the list's search for %s: partial %v", q, got)
		}
	}
}

// A page slow to read (each tag clears the memory of one with a million attributes) is left after a while, and said
// not to be read whole; the next one is found.
func TestSearchSlowPage(t *testing.T) {
	a, app, _ := newTestApp(t)
	defer func(d time.Duration) { searchPageTime = d }(searchPageTime)
	old := publish(t, app, "", map[string]string{"a.md": "medlar"}).ID
	var b strings.Builder
	b.WriteString("<p")
	for i := range 300_000 {
		fmt.Fprintf(&b, " a%d", i)
	}
	b.WriteString(">" + strings.Repeat("<b a>", 500<<10))
	publish(t, app, "", map[string]string{"index.html": b.String()})
	read := func(most time.Duration) (map[string]textHit, bool, time.Duration) {
		searchPageTime = most
		start := time.Now()
		hits, partial, err := a.textHits(t.Context(), mustList(t, a), "medlar")
		if err != nil {
			t.Fatal(err)
		}
		return hits, partial, time.Since(start)
	}
	_, _, whole := read(time.Minute) // on this machine, as busy as it is
	if hits, partial, d := read(100 * time.Millisecond); hits[old].File == "" || !partial || d > whole/2 {
		t.Errorf("%+v partial %v in %v, read whole in %v", hits, partial, d, whole)
	}
}

// Words are found however they are spaced: the full-width space a Japanese keyboard types, &nbsp;, two of them.
func TestSearchSpaces(t *testing.T) {
	a, app, _ := newTestApp(t)
	b, ct := multipartBody(t, map[string]string{"title": "Claude Code", "tags": "my　tag"}, map[string]string{"index.html": "<p>東京　タワー 100&nbsp;km</p>"})
	if rec := post(app, b, ct); rec.Code != 200 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	publish(t, app, "", map[string]string{"index.html": "x"})
	cs := mcpClient(t, a)
	for _, q := range []string{"Claude Code", "claude　code", "Claude  Code ", "東京 タワー", "東京　タワー", "100 km", "100　km", "#my tag", "#　my　tag"} {
		var got struct{ Total int }
		json.Unmarshal(do(app, "GET", "/api/artifacts?limit=9&q="+url.QueryEscape(q), "").Body.Bytes(), &got)
		if got.Total != 1 {
			t.Errorf("%q: %d", q, got.Total)
		}
	}
	if text, isErr := call(t, cs, "list_artifacts", map[string]any{"query": "claude　code"}); isErr || strings.Count(text, `"id"`) != 1 {
		t.Errorf("list_artifacts: %s", text)
	}
}
