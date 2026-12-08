package server

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"artitail/internal/store"
)

// reviseApp: an app whose fake claude answers what reviseAnswer last wrote, after sleep seconds.
func reviseApp(t *testing.T, ans string, sleep int) (*App, string) {
	t.Helper()
	a, _, rec := askApp(t, fmt.Sprintf("sleep %d\n%s\ncat REC/answer", sleep, askInit)) // REC: fakeClaude's record folder
	reviseAnswer(t, rec, ans)
	return a, rec
}

func reviseAnswer(t *testing.T, rec, ans string) {
	t.Helper()
	line, _ := json.Marshal(map[string]any{"type": "result", "subtype": "success", "is_error": false, "result": ans})
	if err := os.WriteFile(filepath.Join(rec, "answer"), append(line, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}
}

func reviseWait(t *testing.T, a *App, id string) reviseState {
	t.Helper()
	for range 200 {
		a.Ask.mu.Lock()
		st := a.Ask.revs[id]
		var s reviseState
		if st != nil {
			s = *st
		}
		a.Ask.mu.Unlock()
		if st != nil && !s.Running {
			return s
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("the revision didn't end")
	return reviseState{}
}

func reviseComment(t *testing.T, a *App, id, text string) string {
	t.Helper()
	rec := do(a.Handler(nil), "POST", "/api/artifacts/"+id+"/comments", `{"version":1,"text":"`+text+`"}`, page...)
	if rec.Code != 200 {
		t.Fatalf("comment: %d %s", rec.Code, rec.Body)
	}
	cs, _ := a.Store.Get(id)
	return cs.Comments[len(cs.Comments)-1].ID
}

func entryText(t *testing.T, a *App, id string, v int, name string) string {
	t.Helper()
	f, err := a.Store.Open(id, v, name)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	b, _ := io.ReadAll(f)
	return string(b)
}

func TestReviseMakesANewVersion(t *testing.T) {
	a, rec := reviseApp(t, "", 0) // the answer is written below, once the comment's id is known
	app := a.Handler(nil)
	m := pub(t, app, map[string]string{"title": "t"}, map[string]string{"index.html": "<h1>Old</h1>\n<p>keep</p>", "style.css": "h1{}"})
	cid := reviseComment(t, a, m.ID, "見出しを New に")
	other := reviseComment(t, a, m.ID, "全部英語に")
	ans, _ := json.Marshal(reviseOut{Edits: []Edit{{Old: "<h1>Old</h1>", New: "<h1>New</h1>"}},
		Resolves: []string{cid, "zzzzzzzz"}, Skipped: []reviseSkip{{other, "範囲が広すぎる"}}})
	reviseAnswer(t, rec, string(ans))

	r := do(app, "POST", "/api/artifacts/"+m.ID+"/revise", "", page...)
	if r.Code != 202 {
		t.Fatalf("revise: %d %s", r.Code, r.Body)
	}
	st := reviseWait(t, a, m.ID)
	if st.Error != nil || st.Version != 2 || st.Resolved != 1 || len(st.Skipped) != 1 || st.Skipped[0].Why != "範囲が広すぎる" {
		t.Fatalf("state: %+v %v", st, st.Error)
	}
	got, _ := a.Store.Get(m.ID)
	if got.Version != 2 || got.CreatedBy != "claude" || !got.Unread() {
		t.Fatalf("v%d by %q unread=%v", got.Version, got.CreatedBy, got.Unread())
	}
	if s := entryText(t, a, m.ID, 2, "index.html"); s != "<h1>New</h1>\n<p>keep</p>" {
		t.Errorf("v2: %q", s)
	}
	if s := entryText(t, a, m.ID, 2, "style.css"); s != "h1{}" {
		t.Errorf("the page's other files are kept: %q", s)
	}
	for _, c := range got.Comments {
		if want := map[string]int{cid: 2, other: 0}[c.ID]; c.DoneIn != want {
			t.Errorf("comment %s done in v%d, want v%d", c.Text, c.DoneIn, want)
		}
	}
	// The owner sees how it went; claude ran with nothing to use, given the comments and the page
	var d map[string]any
	json.Unmarshal(do(app, "GET", "/api/artifacts/"+m.ID, "").Body.Bytes(), &d)
	if rv, _ := d["revise"].(map[string]any); rv == nil || rv["version"] != 2.0 {
		t.Errorf("describe: %v", d["revise"])
	}
	args := recFile(t, rec, "args")
	for _, want := range []string{"--tools\n\n", "--strict-mcp-config", "持ち主のコメントに沿って"} {
		if !strings.Contains(args, want) {
			t.Errorf("args lack %q", want)
		}
	}
	in := recFile(t, rec, "stdin")
	for _, want := range []string{"見出しを New に", cid, `\u003ch1\u003eOld`, "FILE-"} {
		if !strings.Contains(in, want) {
			t.Errorf("input lacks %q", want)
		}
	}
}

func TestReviseEditsThatDontMatch(t *testing.T) {
	ans, _ := json.Marshal(reviseOut{Edits: []Edit{{Old: "<h1>Nope</h1>", New: "x"}}})
	a, _ := reviseApp(t, string(ans), 0)
	app := a.Handler(nil)
	m := pub(t, app, map[string]string{"title": "t"}, map[string]string{"index.html": "<h1>Old</h1>"})
	reviseComment(t, a, m.ID, "直して")
	if r := do(app, "POST", "/api/artifacts/"+m.ID+"/revise", "", page...); r.Code != 202 {
		t.Fatalf("%d %s", r.Code, r.Body)
	}
	if st := reviseWait(t, a, m.ID); st.Error == nil || !strings.Contains(st.Error.Ja, "当たりません") {
		t.Fatalf("%+v", st)
	}
	if got, _ := a.Store.Get(m.ID); got.Version != 1 {
		t.Fatal("no version is made of edits that don't match")
	}
}

func TestReviseGivesWayToANewerVersion(t *testing.T) {
	ans, _ := json.Marshal(reviseOut{Edits: []Edit{{Old: "Old", New: "New"}}})
	a, _ := reviseApp(t, string(ans), 1)
	app := a.Handler(nil)
	m := pub(t, app, map[string]string{"title": "t"}, map[string]string{"index.html": "<h1>Old</h1>"})
	reviseComment(t, a, m.ID, "直して")
	if r := do(app, "POST", "/api/artifacts/"+m.ID+"/revise", "", page...); r.Code != 202 {
		t.Fatalf("%d %s", r.Code, r.Body)
	}
	if r := do(app, "POST", "/api/artifacts/"+m.ID+"/revise", "", page...); r.Code != 409 {
		t.Errorf("a second tap while it runs: %d", r.Code)
	}
	pub(t, app, map[string]string{"id": m.ID}, map[string]string{"index.html": "<h1>Mine</h1>"}) // an agent's, meanwhile
	if st := reviseWait(t, a, m.ID); st.Error == nil || !strings.Contains(st.Error.Ja, "新しい版が出た") {
		t.Fatalf("%+v", st)
	}
	if got, _ := a.Store.Get(m.ID); got.Version != 2 || entryText(t, a, m.ID, 2, "index.html") != "<h1>Mine</h1>" {
		t.Fatal("the agent's version stays the latest")
	}
}

func TestReviseRefuses(t *testing.T) {
	a, _ := reviseApp(t, "{}", 0)
	app := a.Handler(nil)
	m := pub(t, app, map[string]string{"title": "t"}, map[string]string{"index.html": "<p>x</p>"})
	p := "/api/artifacts/" + m.ID + "/revise"
	if r := do(app, "POST", p, "", page...); r.Code != 409 {
		t.Errorf("no open comments: %d", r.Code)
	}
	reviseComment(t, a, m.ID, "直して")
	for name, c := range map[string]struct {
		hdr  []string
		code int
	}{
		"not the owner": {append([]string{"X-Owner", "no"}, page...), 403},
		"not the page":  {nil, 403},
	} {
		if r := do(app, "POST", p, "", c.hdr...); r.Code != c.code {
			t.Errorf("%s: %d", name, r.Code)
		}
	}
	pdf := pub(t, app, map[string]string{"title": "p"}, map[string]string{"a.pdf": "%PDF-1.4"})
	reviseComment(t, a, pdf.ID, "直して")
	if r := do(app, "POST", "/api/artifacts/"+pdf.ID+"/revise", "", page...); r.Code != 409 {
		t.Errorf("a PDF: %d", r.Code)
	}
	big := pub(t, app, map[string]string{"title": "b"}, map[string]string{"index.html": strings.Repeat("a", reviseMaxText+1)})
	reviseComment(t, a, big.ID, "直して")
	if r := do(app, "POST", "/api/artifacts/"+big.ID+"/revise", "", page...); r.Code != 409 {
		t.Errorf("too big: %d", r.Code)
	}
	a.Settings.Update(func(s *store.Settings) { s.Ask = false })
	if r := do(app, "POST", p, "", page...); r.Code != 409 {
		t.Errorf("Ask off: %d", r.Code)
	}
	if a.Ask.revs[m.ID] != nil {
		t.Error("nothing ran")
	}
}

func TestParseRevise(t *testing.T) {
	for _, s := range []string{`{"edits":[]}`, "```json\n{\"edits\":[],\"resolves\":[]}\n```", "はい。\n{\"edits\":[]}"} {
		if _, err := parseRevise(s); err != nil {
			t.Errorf("%q: %v", s, err)
		}
	}
	for _, s := range []string{"", "no", `{"edits":[],"run":"rm -rf"}`} {
		if _, err := parseRevise(s); err == nil {
			t.Errorf("%q read", s)
		}
	}
}
