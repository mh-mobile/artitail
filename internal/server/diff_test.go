package server

import (
	"strings"
	"testing"
)

// The diff route says each file's status against the version before; the first version has none.
func TestDiffRoute(t *testing.T) {
	_, app, _ := newTestApp(t)
	b, ct := multipartBody(t, map[string]string{"title": "t"}, map[string]string{"index.html": "1", "a.txt": "a"})
	m := publishOK(t, app, b, ct)
	b, ct = multipartBody(t, map[string]string{"id": m.ID}, map[string]string{"index.html": "2", "a.txt": "a"})
	publishOK(t, app, b, ct)
	rec := do(app, "GET", "/api/artifacts/"+m.ID+"/diff?v=2", "")
	if body := rec.Body.String(); rec.Code != 200 || !strings.Contains(body, `"from":1`) || !strings.Contains(body, `{"name":"index.html","status":"changed","size":1,"was_size":1}`) || !strings.Contains(body, `{"name":"a.txt","status":"same"}`) {
		t.Errorf("%d %s", rec.Code, body)
	}
	if rec := do(app, "GET", "/api/artifacts/"+m.ID+"/diff?v=1", ""); rec.Code != 404 {
		t.Errorf("v1: %d", rec.Code)
	}
}
