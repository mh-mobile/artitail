package server

import (
	"strings"
	"testing"
)

// related reaches the list (the page links both ways from it), from an upload's field and update_artifact.
func TestRelatedOverHTTPAndMCP(t *testing.T) {
	a, app, _ := newTestApp(t)
	b, ct := multipartBody(t, map[string]string{"title": "page"}, map[string]string{"index.html": "x"})
	page := publishOK(t, app, b, ct)
	b, ct = multipartBody(t, map[string]string{"title": "video", "related": page.ID}, map[string]string{"v.mp4": "x"})
	video := publishOK(t, app, b, ct)
	if rec := do(app, "GET", "/api/artifacts", ""); !strings.Contains(rec.Body.String(), `"related":["`+page.ID+`"]`) {
		t.Errorf("list: %s", rec.Body)
	}
	cs := mcpClient(t, a)
	if text, isErr := call(t, cs, "update_artifact", map[string]any{"id": video.ID, "related": []string{}}); isErr {
		t.Fatal(text)
	}
	if m, _ := a.Store.Get(video.ID); m.Related != nil {
		t.Errorf("cleared: %v", m.Related)
	}
}
