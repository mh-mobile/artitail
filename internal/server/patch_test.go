package server

import (
	"encoding/json"
	"io"
	"strings"
	"testing"

	"artitail/internal/store"
)

// patch_artifact publishes a version with a few strings changed in one file; the other files stay. An edit that
// doesn't match exactly once, a version published meanwhile or a binary file publish nothing.
func TestPatchArtifact(t *testing.T) {
	a, app, _ := newTestApp(t)
	a.Owner = theOwner // its agents mark comments addressed
	m := publish(t, app, "", map[string]string{"index.html": "<h1>Hi</h1><p>a</p><p>a</p>", "img.png": "\x89PNG\x00", "s.css": "b{}"})
	c, _ := a.Store.AddComment(m.ID, "", 1, store.Spot{}, "say hello", "local")
	cid := c.Comments[0].ID
	cs := mcpClient(t, a)
	patch := func(args map[string]any) (PublishOut, string) {
		t.Helper()
		args["id"] = m.ID
		text, isErr := call(t, cs, "patch_artifact", args)
		var out PublishOut
		if isErr {
			return out, text
		}
		json.Unmarshal([]byte(text), &out)
		return out, ""
	}
	read := func(v int, name string) string {
		t.Helper()
		f, err := a.Store.Open(m.ID, v, name)
		if err != nil {
			t.Fatalf("v%d %s: %v", v, name, err)
		}
		defer f.Close()
		b, _ := io.ReadAll(f)
		return string(b)
	}
	edits := func(kv ...string) (out []map[string]any) {
		for i := 0; i < len(kv); i += 2 {
			out = append(out, map[string]any{"old": kv[i], "new": kv[i+1]})
		}
		return
	}
	out, e := patch(map[string]any{"edits": edits("Hi", "Hello", "<p>a</p><p>a</p>", "<p>b</p>"), "resolves": []string{cid}, "base_version": 1, "request_id": "r1"})
	if e != "" || out.Version != 2 || len(out.Resolved) != 1 || len(out.Dropped) != 0 {
		t.Fatalf("patch: %+v %s", out, e)
	}
	if got := read(2, "index.html"); got != "<h1>Hello</h1><p>b</p>" {
		t.Errorf("v2: %q", got)
	}
	if read(2, "img.png") != "\x89PNG\x00" || read(2, "s.css") != "b{}" || read(1, "index.html") != "<h1>Hi</h1><p>a</p><p>a</p>" {
		t.Error("the other files, or v1, changed")
	}
	// A retry gets the first result, not "not found" for edits already made
	if again, e := patch(map[string]any{"edits": edits("Hi", "Hello", "<p>a</p><p>a</p>", "<p>b</p>"), "base_version": 1, "request_id": "r1"}); e != "" || again.Version != 2 {
		t.Errorf("retry: %+v %s", again, e)
	}
	for _, c := range []struct {
		args map[string]any
		want string
	}{
		{map[string]any{"edits": edits("nope", "x")}, "not found"},
		{map[string]any{"edits": edits("p>", "x")}, "found 2 times"},
		{map[string]any{"edits": edits("Hello", "A", "Hello", "B")}, "edits[1]: old not found"}, // all or none
		{map[string]any{"edits": edits("", "x")}, "empty"},
		{map[string]any{"edits": edits("Hello", "ababa", "aba", "x")}, "edits[1]: old found 2 times"},
		{map[string]any{"edits": []map[string]any{}}, "1 to 50"},
		{map[string]any{"edits": edits("b", "c"), "base_version": 1}, "the latest is v2"},
		{map[string]any{"edits": edits("PNG", "x"), "path": "img.png"}, "not UTF-8"},
		{map[string]any{"edits": edits("b", "c"), "path": "no.css"}, "no such file"},
	} {
		if _, e := patch(c.args); !strings.Contains(e, c.want) {
			t.Errorf("%v: %q, want %q", c.args, e, c.want)
		}
	}
	if m, _ := a.Store.Get(m.ID); m.Version != 2 {
		t.Errorf("a refused patch published v%d", m.Version)
	}
	// Another file than the entry, named in another case
	if out, e := patch(map[string]any{"edits": edits("b{}", "b{color:red}"), "path": "S.css"}); e != "" || out.Version != 3 || read(3, "s.css") != "b{color:red}" || read(3, "index.html") != "<h1>Hello</h1><p>b</p>" {
		t.Errorf("s.css: %+v %s", out, e)
	}
}
