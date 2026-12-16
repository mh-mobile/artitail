package server

import (
	"bytes"
	"context"
	"encoding/json"
	"image/png"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const testInk = `{"ink":1,"strokes":[{"id":"a","tool":"pen","color":"ink","width":4,"points":[0,0,90,40]}]}`

// Ink is drawn as SVG on request (?render) with nothing in it that runs; as it is, it is its JSON; one that can't
// be read shows its source. A board's handwriting is an image of that SVG on the page without scripts.
func TestInkRender(t *testing.T) {
	a, app, files := newTestApp(t)
	board := `{"nodes":[{"id":"h","type":"file","file":"handwriting/x.ink","x":0,"y":0,"width":90,"height":40}]}`
	body, ct := multipartBody(t, nil, map[string]string{"b.canvas": board, "handwriting/x.ink": testInk})
	m := publishOK(t, app, body, ct)
	get := func(p string) *httptest.ResponseRecorder {
		rr := httptest.NewRecorder()
		req := httptest.NewRequest("GET", p, nil)
		req.Host = "example.com:8081"
		files.ServeHTTP(rr, req)
		return rr
	}
	rr := get("/" + m.ID + "/v1/handwriting/x.ink?render")
	if rr.Code != 200 || rr.Header().Get("Content-Type") != "image/svg+xml" || !strings.HasPrefix(rr.Body.String(), "<svg") ||
		!strings.Contains(rr.Header().Get("Content-Security-Policy"), "default-src 'none'") || strings.Contains(rr.Header().Get("Content-Security-Policy"), "allow-scripts") {
		t.Errorf("render: %d %q %q %.80s", rr.Code, rr.Header().Get("Content-Type"), rr.Header().Get("Content-Security-Policy"), rr.Body.String())
	}
	if rr := get("/" + m.ID + "/v1/handwriting/x.ink"); !strings.HasPrefix(rr.Header().Get("Content-Type"), "application/json") || rr.Body.String() != testInk {
		t.Errorf("as it is: %q %q", rr.Header().Get("Content-Type"), rr.Body.String())
	}
	if h := get("/" + m.ID + "/v1/b.canvas?render").Body.String(); !strings.Contains(h, `<img loading="lazy" alt="handwriting/x.ink" src="./handwriting/x.ink?render">`) {
		t.Errorf("board page: %s", h)
	}
	// One kept from before checks (written to the disk by hand): its source, as text
	body, ct = multipartBody(t, nil, map[string]string{"w.ink": testInk})
	m2 := publishOK(t, app, body, ct)
	if err := os.WriteFile(filepath.Join(a.Store.Dir(), m2.ID, "v1", "w.ink"), []byte(`{"ink":1,"strokes":[{"id":"<script>"}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if rr := get("/" + m2.ID + "/v1/w.ink?render"); !strings.HasPrefix(rr.Header().Get("Content-Type"), "text/html") || !strings.Contains(rr.Body.String(), "&lt;script&gt;") {
		t.Errorf("unreadable: %q %s", rr.Header().Get("Content-Type"), rr.Body.String())
	}
}

// get_artifact on ink returns its JSON and its picture, for an agent to look at.
func TestInkOverMCP(t *testing.T) {
	a, app, _ := newTestApp(t)
	body, ct := multipartBody(t, nil, map[string]string{"w.ink": testInk})
	m := publishOK(t, app, body, ct)
	cs := mcpClient(t, a)
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: "get_artifact", Arguments: map[string]any{"id": m.ID}})
	if err != nil || res.IsError || len(res.Content) != 2 {
		t.Fatalf("%v %+v", err, res)
	}
	var out struct{ Text, Path string }
	if err := json.Unmarshal([]byte(res.Content[0].(*mcp.TextContent).Text), &out); err != nil || out.Text != testInk || out.Path != "w.ink" {
		t.Errorf("text: %v %+v", err, out)
	}
	img, ok := res.Content[1].(*mcp.ImageContent)
	if !ok || img.MIMEType != "image/png" {
		t.Fatalf("no picture: %+v", res.Content[1])
	}
	if p, err := png.Decode(bytes.NewReader(img.Data)); err != nil || p.Bounds().Dx() == 0 {
		t.Errorf("png: %v", err)
	}
}
