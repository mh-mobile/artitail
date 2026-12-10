package server

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
)

// A version the owner hasn't seen is unread: published from a terminal or by an agent, or by anyone else. The
// owner's publish from the page or the app isn't. Only the owner sees the mark, and only the owner clears it,
// by seeing the latest version; a deleted newer version leaves the one they saw read.
func TestUnread(t *testing.T) {
	a, app, _ := newTestApp(t)
	a.Owner = func(r *http.Request) (bool, error) { return r.Header.Get("X-Member") == "", nil }
	member := []string{"X-Member", "1"}
	unread := func(id string, hdr ...string) (row, detail bool) {
		t.Helper()
		var l struct{ Artifacts []listRow }
		json.Unmarshal(do(app, "GET", "/api/artifacts", "", hdr...).Body.Bytes(), &l)
		for _, r := range l.Artifacts {
			if r.ID == id {
				row = r.Unread
			}
		}
		var d struct{ Unread bool }
		json.Unmarshal(do(app, "GET", "/api/artifacts/"+id, "", hdr...).Body.Bytes(), &d)
		return row, d.Unread
	}
	seen := func(id string, v int, hdr ...string) int {
		return do(app, "POST", "/api/artifacts/"+id+"/seen", fmt.Sprintf(`{"version":%d}`, v), append(append([]string{}, page...), hdr...)...).Code
	}

	m := publish(t, app, "", map[string]string{"a.html": "1"}) // curl, the owner's
	if r, d := unread(m.ID); !r || !d {
		t.Errorf("a terminal's publish: row %v, detail %v", r, d)
	}
	if r, d := unread(m.ID, member...); r || d {
		t.Error("another member is told what the owner has seen")
	}
	if c := seen(m.ID, 1, member...); c != 403 {
		t.Errorf("another member's seen: %d", c)
	}
	if r, _ := unread(m.ID); !r {
		t.Error("another member made it read")
	}
	publish(t, app, m.ID, map[string]string{"a.html": "2"})
	if c := seen(m.ID, 1); c != 204 { // the viewer showed v1 while v2 came
		t.Errorf("seen v1: %d", c)
	}
	if r, _ := unread(m.ID); !r {
		t.Error("seeing v1 made v2 read")
	}
	if c := seen(m.ID, 2); c != 204 {
		t.Errorf("seen v2: %d", c)
	}
	if r, d := unread(m.ID); r || d {
		t.Error("seen, still unread")
	}
	// v3 comes and goes: v2, seen, is read
	publish(t, app, m.ID, map[string]string{"a.html": "3"})
	if _, err := a.Store.DeleteVersion(m.ID, 3); err != nil {
		t.Fatal(err)
	}
	if r, _ := unread(m.ID); r {
		t.Error("v3 deleted: v2 is unread")
	}
	if seen(m.ID, 3) != 204 {
		t.Error("a late word about v3")
	}
	// v4 and v5, neither seen; v5 goes: v4 is still unread
	publish(t, app, m.ID, map[string]string{"a.html": "4"})
	publish(t, app, m.ID, map[string]string{"a.html": "5"})
	if _, err := a.Store.DeleteVersion(m.ID, 5); err != nil {
		t.Fatal(err)
	}
	if r, _ := unread(m.ID); !r {
		t.Error("the newest deleted: the one before, never seen, is read")
	}
	if seen(m.ID, 4); func() bool { r, _ := unread(m.ID); return r }() {
		t.Error("seen v4, still unread")
	}
	// Unread again, as the owner asks; another member can't
	again := func(hdr ...string) int {
		return do(app, "POST", "/api/artifacts/"+m.ID+"/seen", `{"version":4,"unread":true}`, append(append([]string{}, page...), hdr...)...).Code
	}
	if c := again(member...); c != 403 {
		t.Errorf("another member's unread: %d", c)
	}
	if r, _ := unread(m.ID); r {
		t.Error("another member made it unread")
	}
	if c := again(); c != 204 {
		t.Errorf("unread: %d", c)
	}
	if r, d := unread(m.ID); !r || !d {
		t.Errorf("unread again: row %v, detail %v", r, d)
	}
	if seen(m.ID, 4); func() bool { r, _ := unread(m.ID); return r }() {
		t.Error("seen again, still unread")
	}

	// The owner's publish from the page is seen; another member's from the page, and an agent's, aren't
	body, ct := multipartBody(t, map[string]string{"title": "t"}, map[string]string{"a.html": "x"})
	var out struct{ Artifact struct{ ID string } }
	json.Unmarshal(post(app, body, ct, "Sec-Fetch-Site", "same-origin").Body.Bytes(), &out)
	if r, _ := unread(out.Artifact.ID); r || out.Artifact.ID == "" {
		t.Errorf("the owner's own publish from the page is unread (%q)", out.Artifact.ID)
	}
	body, ct = multipartBody(t, map[string]string{"title": "t"}, map[string]string{"a.html": "x"})
	json.Unmarshal(post(app, body, ct, "Sec-Fetch-Site", "same-origin", "X-Member", "1").Body.Bytes(), &out)
	if r, _ := unread(out.Artifact.ID); !r {
		t.Error("another member's publish isn't unread")
	}
	text, _ := call(t, mcpClient(t, a), "publish_artifact", map[string]any{"title": "t", "project": "", "files": []map[string]any{{"path": "a.html", "content": "x"}}})
	var p PublishOut
	json.Unmarshal([]byte(text), &p)
	if r, _ := unread(p.ID); !r {
		t.Error("an agent's publish isn't unread")
	}
	// Not in a backup: what the owner has looked at is theirs
	var buf bytes.Buffer
	if _, err := a.Store.Export(&buf); err != nil {
		t.Fatal(err)
	}
	z, _ := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	for _, f := range z.File {
		if strings.HasSuffix(f.Name, "meta.json") {
			rc, _ := f.Open()
			b, _ := io.ReadAll(rc)
			rc.Close()
			if bytes.Contains(b, []byte("unseen")) {
				t.Errorf("%s: %s", f.Name, b)
			}
		}
	}
}
