package server

import (
	"encoding/json"
	"strings"
	"testing"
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
