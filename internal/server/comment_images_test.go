package server

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/jpeg"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"artitail/internal/store"
)

func jpegOf(w, h int) []byte {
	var b bytes.Buffer
	jpeg.Encode(&b, image.NewGray(image.Rect(0, 0, w, h)), nil)
	return b.Bytes()
}

// The owner's pictures on a comment: sent with it, read back under their URLs, by a bot only on what it made.
func TestCommentImagesOverHTTP(t *testing.T) {
	a, app := botApp(t)
	body, ct := multipartBody(t, nil, map[string]string{"a.html": "x"})
	var out struct{ Artifact *store.Meta }
	json.Unmarshal(post(app, body, ct, bot1...).Body.Bytes(), &out)
	id := out.Artifact.ID
	pic := jpegOf(6, 4)
	send := func(version int, pics ...[]byte) int {
		b, _ := json.Marshal(map[string]any{"version": version, "text": "", "images": pics})
		return do(app, "POST", "/api/artifacts/"+id+"/comments", string(b), page...).Code
	}
	big := append(bytes.Clone(pic), make([]byte, 1<<20)...) // four of these: over the 64 KB other bodies may have
	if c := send(1, big, big, big, pic); c != 200 {
		t.Fatalf("four: %d", c)
	}
	if c := send(1, pic, pic, pic, pic, pic); c != 400 {
		t.Errorf("five: %d", c)
	}
	if c := send(1, []byte("<svg>")); c != 400 {
		t.Errorf("not a JPEG: %d", c)
	}
	cs := comments(t, a, id)
	if len(cs) != 1 || cs[0].Images != 4 {
		t.Fatalf("%+v", cs)
	}
	u := "/api/artifacts/" + id + "/comments/" + cs[0].ID + "/images/"
	rec := do(app, "GET", u+"4", "")
	if h := rec.Header(); rec.Code != 200 || !bytes.Equal(rec.Body.Bytes(), pic) || h.Get("Content-Type") != "image/jpeg" || h.Get("X-Content-Type-Options") != "nosniff" || !strings.Contains(h.Get("Content-Security-Policy"), "sandbox") {
		t.Errorf("read: %d %v", rec.Code, h)
	}
	for path, want := range map[string]int{u + "5": 404, u + "0": 404, u + "x": 404, strings.Replace(u, cs[0].ID, "00000000", 1) + "1": 404} {
		if rec := do(app, "GET", path, ""); rec.Code != want || rec.Header().Get("Cache-Control") != "no-store" {
			t.Errorf("%s: %d", path, rec.Code)
		}
	}
	if rec := do(app, "GET", u+"4", "", bot1...); rec.Code != 200 {
		t.Errorf("the bot that made it: %d", rec.Code)
	}
	if rec := do(app, "GET", u+"4", "", bot2...); rec.Code != 404 {
		t.Errorf("another bot: %d", rec.Code)
	}
}

// get_artifact gives the open comments' pictures to the agent's model, each said whose it is: eight at most, the
// others by URL (as all are in the JSON), after a whiteboard's own picture, and not again with each file read.
func TestCommentImagesOverMCP(t *testing.T) {
	a, app, _ := newTestApp(t)
	body, ct := multipartBody(t, nil, map[string]string{"w.ink": testInk})
	m := publishOK(t, app, body, ct)
	for i := range 3 { // 4 pictures each, told apart by their width
		p := [][]byte{}
		for j := range 4 {
			p = append(p, jpegOf(10*(i+1)+j, 1))
		}
		if _, err := a.Store.AddComment(m.ID, "", 1, store.Spot{}, "", "me", p...); err != nil {
			t.Fatal(err)
		}
	}
	m, _ = a.Store.AddComment(m.ID, "", 1, store.Spot{}, "done", "me", jpegOf(99, 1))
	m, _ = a.Store.SetCommentDone(m.ID, m.Comments[3].ID, true)
	cs := mcpClient(t, a)
	get := func(args map[string]any) []mcp.Content {
		t.Helper()
		args["id"] = m.ID
		res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: "get_artifact", Arguments: args})
		if err != nil || res.IsError {
			t.Fatalf("%v %+v", err, res)
		}
		return res.Content
	}
	c := get(map[string]any{})
	if len(c) != 1+1+2*8+1 { // the JSON, the whiteboard, eight with their lines, the rest said
		t.Fatalf("%d parts", len(c))
	}
	var out struct {
		Images   map[string][]string `json:"comment_images"`
		Pictures []string
	}
	json.Unmarshal([]byte(c[0].(*mcp.TextContent).Text), &out)
	if len(out.Images) != 3 {
		t.Errorf("URLs: %v", out.Images)
	}
	if len(out.Pictures) != 9 || out.Pictures[0] != "w.ink, as drawn" { // in the order of the images, the lines aside
		t.Fatalf("said: %q", out.Pictures)
	}
	for i := range 8 {
		cid, n := m.Comments[i/4].ID, i%4
		u := fmt.Sprintf("%s/api/artifacts/%s/comments/%s/images/%d", a.AppURL, m.ID, cid, n+1)
		if s := c[2+2*i].(*mcp.TextContent).Text; !strings.Contains(s, fmt.Sprintf("%d of 4 on comment %s (%s)", n+1, cid, u)) || out.Images[cid][n] != u {
			t.Errorf("%d: %s, %v", i, s, out.Images[cid])
		}
		if s := out.Pictures[1+i]; s != fmt.Sprintf("the owner's picture %d of 4 on comment %s", n+1, cid) {
			t.Errorf("%d: said %s", i, s)
		}
		img := c[3+2*i].(*mcp.ImageContent)
		if p, err := jpeg.DecodeConfig(bytes.NewReader(img.Data)); err != nil || img.MIMEType != "image/jpeg" || p.Width != 10*(i/4+1)+n {
			t.Errorf("%d: another picture: %v %+v (%s)", i, err, p, base64.StdEncoding.EncodeToString(img.Data[:8]))
		}
	}
	if s := c[18].(*mcp.TextContent).Text; !strings.Contains(s, "4 more") {
		t.Errorf("the rest: %s", s)
	}
	if c := get(map[string]any{"path": "w.ink"}); len(c) != 2 {
		t.Errorf("reading a file: %d parts", len(c))
	}
}
