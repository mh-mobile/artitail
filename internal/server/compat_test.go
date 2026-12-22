package server

import (
	"bytes"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/textproto"
	"strings"
	"testing"

	"artitail/internal/store"
)

// form is a multipart body with its fields in the order given (name, value, …), then the files (name, content, …).
func form(fields []string, files ...string) (*bytes.Buffer, string) {
	var b bytes.Buffer
	w := multipart.NewWriter(&b)
	for i := 0; i+1 < len(fields); i += 2 {
		w.WriteField(fields[i], fields[i+1])
	}
	for i := 0; i+1 < len(files); i += 2 {
		h := textproto.MIMEHeader{}
		h.Set("Content-Disposition", `form-data; name="file"; filename="`+files[i]+`"`)
		p, _ := w.CreatePart(h)
		p.Write([]byte(files[i+1]))
	}
	w.Close()
	return &b, w.FormDataContentType()
}

// What v0.106's clients send keeps working: the page's and the app's uploads and board saves, an agent's curl and
// its MCP calls, none of them with a field added since. Each answer keeps what they read of it.
func TestV0106RequestShapes(t *testing.T) {
	a, app, _ := newTestApp(t)
	a.Owner = theOwner
	cs := mcpClient(t, a)
	var id string
	latest := func() *store.Meta {
		m, err := a.Store.Get(id)
		if err != nil {
			t.Fatal(err)
		}
		return m
	}
	upload := func(want int, hdr []string, fields []string, files ...string) map[string]json.RawMessage {
		t.Helper()
		b, ct := form(fields, files...)
		rec := post(app, b, ct, hdr...)
		if rec.Code != want {
			t.Fatalf("%v: %d %s", fields, rec.Code, rec.Body)
		}
		var out map[string]json.RawMessage
		json.Unmarshal(rec.Body.Bytes(), &out)
		return out
	}
	artifact := func(out map[string]json.RawMessage) (m store.Meta) {
		t.Helper()
		if err := json.Unmarshal(out["artifact"], &m); err != nil {
			t.Fatalf("no artifact: %v", out)
		}
		return m
	}
	curl, pageUp, appUp := []string{}, []string{"Sec-Fetch-Site", "same-origin"}, []string{appHeader, "1"}
	board := `{"nodes":[{"id":"a","type":"text","x":0,"y":0,"width":260,"height":120,"text":"a"}],"edges":[]}`

	// An agent's curl: a new artifact, its fields with --form-string, files with -F (directories kept)
	m := artifact(upload(200, curl, []string{"title", "t", "description", "d", "tags", "a,b", "project", "p"}, "index.html", "1", "assets/x.png", "png"))
	id = m.ID
	if m.Version != 1 || m.Title != "t" || strings.Join(m.Tags, ",") != "a,b" || m.Project != "p" || strings.Join(m.Files, ",") != "assets/x.png,index.html" {
		t.Fatalf("new: %+v", m)
	}
	// A new version, and one keeping the files (keep_files, entry, change_note, base_version, related)
	if m := artifact(upload(200, curl, []string{"id", id}, "index.html", "2")); m.Version != 2 || len(m.Files) != 1 {
		t.Errorf("v2: %+v", m)
	}
	other := artifact(upload(200, curl, []string{"title", "o"}, "o.html", "o")).ID
	if m := artifact(upload(200, curl, []string{"id", id, "keep_files", "true", "entry", "index.html", "change_note", "c", "base_version", "2", "related", other}, "a.css", "x")); m.Version != 3 || len(m.Files) != 2 || m.Versions[2].ChangeNote != "c" || len(m.Related) != 1 {
		t.Errorf("v3: %+v", m)
	}
	upload(409, curl, []string{"id", id, "base_version", "2"}, "index.html", "stale")
	// The same request again with its Idempotency-Key: the first one's answer, not a second version, though someone
	// else's came between: the artifact as its version left it, which it may publish from (base_version)
	k := []string{"Idempotency-Key", "k1"}
	first := artifact(upload(200, k, []string{"id", id}, "index.html", "4"))
	upload(200, curl, []string{"id", id}, "index.html", "someone else's")
	if again := artifact(upload(200, k, []string{"id", id}, "index.html", "4")); first.Version != 4 || again.Version != 4 || len(again.Versions) != 4 || latest().Version != 5 {
		t.Errorf("replayed v%d of v%d, latest v%d", again.Version, first.Version, latest().Version)
	}
	upload(400, k, []string{"id", id}, "index.html", "other")
	// The page's comment, then the owner's agent's version that addresses it (resolves)
	rec := do(app, "POST", "/api/artifacts/"+id+"/comments", `{"version":4,"text":"fix it"}`, page...)
	var cm struct{ Artifact store.Meta }
	if json.Unmarshal(rec.Body.Bytes(), &cm); rec.Code != 200 || len(cm.Artifact.Comments) != 1 {
		t.Fatalf("comment: %d %s", rec.Code, rec.Body)
	}
	cid := cm.Artifact.Comments[0].ID
	out := upload(200, curl, []string{"id", id, "resolves", cid + ",nope"}, "index.html", "5")
	if !strings.Contains(string(out["resolved"]), cid) || !strings.Contains(string(out["not_resolved"]), "nope") {
		t.Errorf("resolves: %s %s", out["resolved"], out["not_resolved"])
	}
	// The page and the app: a board saved as a new version (keep_files, entry, base_version), the comments reopened
	// one by one when it saved over another's
	b := artifact(upload(200, pageUp, []string{"title", "b"}, "b.canvas", board))
	for i, hdr := range [][]string{pageUp, appUp} {
		v := b.Version + i
		m := artifact(upload(200, hdr, []string{"id", b.ID, "entry", "b.canvas", "keep_files", "true", "base_version", fmt.Sprint(v)}, "b.canvas", strings.Replace(board, `"a"}`, fmt.Sprintf(`"a%d"}`, i), 1)))
		if m.Version != v+1 || m.Entry != "b.canvas" {
			t.Errorf("board save: %+v", m)
		}
	}
	for _, body := range []string{`{"done":false}`, `{"done":true}`} {
		if rec := do(app, "PATCH", "/api/artifacts/"+id+"/comments/"+cid, body, page...); rec.Code != 200 {
			t.Errorf("comment %s: %d %s", body, rec.Code, rec.Body)
		}
	}
	if rec := do(app, "PATCH", "/api/artifacts/"+id+"/comments/"+cid, `{"done":false}`, appHeader, "1", "Content-Type", "application/json"); rec.Code != 200 {
		t.Errorf("app's reopen: %d %s", rec.Code, rec.Body)
	}

	// MCP, as v0.106's tools take their arguments
	tool := func(name string, args map[string]any) PublishOut {
		t.Helper()
		text, isErr := call(t, cs, name, args)
		var out PublishOut
		if json.Unmarshal([]byte(text), &out); isErr || out.ID == "" {
			t.Fatalf("%s %v: %s", name, args, text)
		}
		return out
	}
	files := []map[string]any{{"path": "index.html", "content": "<p>hi</p>"}}
	p := tool("publish_artifact", map[string]any{"title": "m", "project": "", "files": files, "request_id": "r1"})
	if again := tool("publish_artifact", map[string]any{"title": "m", "project": "", "files": files, "request_id": "r1"}); p.Version != 1 || fmt.Sprint(again) != fmt.Sprint(p) {
		t.Errorf("publish again: %+v, first %+v", again, p)
	}
	if out := tool("publish_artifact", map[string]any{"id": p.ID, "project": "", "files": []map[string]any{{"path": "a.css", "content": "x"}}, "keep_files": true, "base_version": 1, "change_note": "n"}); out.Version != 2 || out.Dropped != nil {
		t.Errorf("keep_files: %+v", out)
	}
	if out := tool("patch_artifact", map[string]any{"id": p.ID, "edits": []map[string]any{{"old": "hi", "new": "ho"}}, "base_version": 2, "request_id": "r2"}); out.Version != 3 {
		t.Errorf("patch: %+v", out)
	}
	if out := tool("update_artifact", map[string]any{"id": p.ID, "title": "m2", "tags": []string{"x"}}); out.Version != 3 {
		t.Errorf("update: %+v", out)
	}
	ops := []map[string]any{{"op": "add_node", "node": map[string]any{"type": "text", "text": "n", "x": 0, "y": 0}}}
	if out := tool("edit_board", map[string]any{"id": b.ID, "ops": ops, "base_version": b.Version + 2, "request_id": "r3", "resolves": []string{}}); out.Version != b.Version+3 {
		t.Errorf("edit_board: %+v", out)
	}
	if out := tool("edit_board", map[string]any{"id": b.ID, "ops": ops, "base_version": b.Version + 2, "request_id": "r3"}); out.Version != b.Version+3 {
		t.Errorf("edit_board again: %+v", out)
	}
}
