package server

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestChangeNotePublishPaths(t *testing.T) {
	a, h, _ := newTestApp(t)
	a.Owner = theOwner
	b, ct := multipartBody(t, map[string]string{"change_note": "HTTP の説明"}, map[string]string{"a.html": "before"})
	m := publishOK(t, h, b, ct)
	if m.Versions[0].ChangeNote != "HTTP の説明" {
		t.Fatal("HTTP note lost")
	}
	b, ct = multipartBody(t, map[string]string{"id": m.ID, "change_note": strings.Repeat("x", 201)}, map[string]string{"a.html": "before"})
	if r := post(h, b, ct); r.Code != 400 {
		t.Fatalf("invalid HTTP note: %d %s", r.Code, r.Body)
	}
	cs := mcpClient(t, a)
	run := func(tool string, args map[string]any) PublishOut {
		t.Helper()
		text, bad := call(t, cs, tool, args)
		var out PublishOut
		if bad || json.Unmarshal([]byte(text), &out) != nil {
			t.Fatalf("%s: %s", tool, text)
		}
		saved, err := a.Store.Get(out.ID)
		if err != nil || saved.Versions[len(saved.Versions)-1].ChangeNote != args["change_note"] {
			t.Fatalf("%s note: %+v %v", tool, saved, err)
		}
		return out
	}
	run("patch_artifact", map[string]any{"id": m.ID, "change_note": "patch の説明", "edits": []map[string]string{{"old": "before", "new": "after"}}})
	board := run("publish_artifact", map[string]any{"project": "", "change_note": "ボードを追加", "files": []map[string]string{{"path": "a.canvas", "content": `{"nodes":[],"edges":[]}`}}})
	run("edit_board", map[string]any{"id": board.ID, "change_note": "メモを追加", "ops": []map[string]any{{"op": "add_node", "node": map[string]any{"type": "text", "text": "hi", "x": 0, "y": 0}}}})
	if text, bad := call(t, cs, "patch_artifact", map[string]any{"id": m.ID, "change_note": "bad\nnote", "edits": []map[string]string{{"old": "after", "new": "invalid"}}}); !bad {
		t.Fatalf("invalid MCP note: %s", text)
	}
	if got, _ := a.Store.Get(m.ID); got.Version != 2 {
		t.Fatal("invalid note created version")
	}
}
