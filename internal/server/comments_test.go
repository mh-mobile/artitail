package server

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"artitail/internal/store"
)

// commentApp: the owner is whoever doesn't say X-Owner: no.
func commentApp(t *testing.T) (*App, http.Handler) {
	a, _, _ := newTestApp(t)
	a.Owner = func(r *http.Request) (bool, error) { return r.Header.Get("X-Owner") != "no", nil }
	return a, a.Handler(nil)
}

func comments(t *testing.T, a *App, id string) []store.Comment {
	t.Helper()
	m, err := a.Store.Get(id)
	if err != nil {
		t.Fatal(err)
	}
	return m.Comments
}

func TestComments(t *testing.T) {
	a, app := commentApp(t)
	m := publish(t, app, "", map[string]string{"a.html": "x"})
	p := "/api/artifacts/" + m.ID + "/comments"
	for name, c := range map[string]struct {
		body string
		hdr  []string
		code int
	}{
		"not the owner":     {`{"version":1,"text":"x"}`, append([]string{"X-Owner", "no"}, page...), 403},
		"not the page":      {`{"version":1,"text":"x"}`, nil, 403},
		"the app, not JSON": {`{"version":1,"text":"x"}`, []string{"Artitail-App", "1"}, 403},
		"latest (v0)":       {`{"version":0,"text":"x"}`, page, 404},
		"missing version":   {`{"version":2,"text":"x"}`, page, 404},
		"empty":             {`{"version":1,"text":"  "}`, page, 400},
		"too long":          {`{"version":1,"text":"` + strings.Repeat("あ", store.CommentMaxText+1) + `"}`, page, 400},
		"forged author":     {`{"version":1,"text":"x","by":"someone"}`, page, 400},
	} {
		if rec := do(app, "POST", p, c.body, c.hdr...); rec.Code != c.code {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body)
		}
	}
	if len(comments(t, a, m.ID)) != 0 {
		t.Fatal("a refused comment was kept")
	}
	if rec := do(app, "POST", p, `{"version":1,"at":3.5,"text":" 色を変えて "}`, page...); rec.Code != 200 {
		t.Fatalf("add: %d %s", rec.Code, rec.Body)
	}
	cs := comments(t, a, m.ID)
	if len(cs) != 1 || cs[0].Text != "色を変えて" || cs[0].By != "local" || cs[0].At != nil || !regexp.MustCompile(`^[0-9a-f]{8}$`).MatchString(cs[0].ID) || cs[0].DoneIn != 0 {
		t.Fatalf("%+v", cs) // at: not a video, so dropped
	}
	if got, _ := a.Store.Get(m.ID); !got.Updated.Equal(m.Updated) {
		t.Error("a comment moved the artifact in the list")
	}
	cp := p + "/" + cs[0].ID
	publish(t, app, m.ID, map[string]string{"a.html": "y"})
	if rec := do(app, "PATCH", cp, `{"done":true}`, append([]string{"X-Owner", "no"}, page...)...); rec.Code != 403 {
		t.Errorf("non-owner marked it: %d", rec.Code)
	}
	if do(app, "PATCH", cp, `{"done":true}`, page...); comments(t, a, m.ID)[0].DoneIn != 2 {
		t.Error("not done in the latest version")
	}
	for _, body := range []string{`{}`, `{"done":null}`} { // nothing said: nothing changes
		if rec := do(app, "PATCH", cp, body, page...); rec.Code != 400 || comments(t, a, m.ID)[0].DoneIn != 2 {
			t.Errorf("%s: %d, done in %d", body, rec.Code, comments(t, a, m.ID)[0].DoneIn)
		}
	}
	if do(app, "PATCH", cp, `{"done":false}`, page...); comments(t, a, m.ID)[0].DoneIn != 0 {
		t.Error("not open again")
	}
	if rec := do(app, "PATCH", p+"/00000000", `{"done":true}`, page...); rec.Code != 404 {
		t.Errorf("unknown comment: %d", rec.Code)
	}
	if rec := do(app, "DELETE", cp, "", "X-Owner", "no", "Sec-Fetch-Site", "same-origin", "Content-Type", "application/json"); rec.Code != 403 {
		t.Errorf("non-owner deleted it: %d", rec.Code)
	}
	if rec := do(app, "DELETE", cp, "", page...); rec.Code != 200 || len(comments(t, a, m.ID)) != 0 {
		t.Errorf("delete: %d", rec.Code)
	}
	// The iOS app is the page too: its header in place of the browser's
	app1 := []string{"Artitail-App", "1", "Content-Type", "application/json"}
	if rec := do(app, "POST", p, `{"version":2,"text":"from the app"}`, app1...); rec.Code != 200 || len(comments(t, a, m.ID)) != 1 {
		t.Fatalf("the app's comment: %d %s", rec.Code, rec.Body)
	}
	if rec := do(app, "DELETE", p+"/"+comments(t, a, m.ID)[0].ID, "", app1...); rec.Code != 200 {
		t.Fatalf("the app's delete: %d", rec.Code)
	}
	// At most store.CommentsMax: refused, nothing dropped
	for i := range store.CommentsMax {
		if _, err := a.Store.AddComment(m.ID, "", 1, store.Spot{}, fmt.Sprint(i), "local"); err != nil {
			t.Fatal(err)
		}
	}
	if rec := do(app, "POST", p, `{"version":1,"text":"one more"}`, page...); rec.Code != 400 || len(comments(t, a, m.ID)) != store.CommentsMax {
		t.Errorf("over the limit: %d", rec.Code)
	}
}

// A new version says which comments it addresses, in the same write; only the owner's call counts.
// Deleting that version opens them again.
func TestCommentsResolve(t *testing.T) {
	a, app := commentApp(t)
	m := publish(t, app, "", map[string]string{"a.html": "x"})
	c1, _ := a.Store.AddComment(m.ID, "", 1, store.Spot{}, "one", "local")
	c2, _ := a.Store.AddComment(m.ID, "", 1, store.Spot{}, "two", "local")
	id1, id2 := c1.Comments[0].ID, c2.Comments[1].ID
	up := func(owner string, resolves string) map[string]any {
		body, ct := multipartBody(t, map[string]string{"id": m.ID, "resolves": resolves}, map[string]string{"a.html": "y"})
		rec := post(app, body, ct, "X-Owner", owner)
		var out map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || rec.Code != 200 {
			t.Fatalf("%d %s", rec.Code, rec.Body)
		}
		return out
	}
	if out := up("no", id1); comments(t, a, m.ID)[0].DoneIn != 0 || fmt.Sprint(out["not_resolved"]) != "["+id1+"]" { // someone else's version
		t.Fatalf("a non-owner's resolves: %v %+v", out, comments(t, a, m.ID))
	}
	out := up("yes", id1+",nope")
	if cs := comments(t, a, m.ID); cs[0].DoneIn != 3 || cs[1].DoneIn != 0 {
		t.Fatalf("%+v", cs)
	}
	if fmt.Sprint(out["resolved"], out["not_resolved"]) != "["+id1+"] [nope]" {
		t.Errorf("reported %v %v", out["resolved"], out["not_resolved"])
	}
	up("yes", id1+","+id2) // done before: stays done in v3
	if cs := comments(t, a, m.ID); cs[0].DoneIn != 3 || cs[1].DoneIn != 4 {
		t.Fatalf("%+v", cs)
	}
	if _, err := a.Store.DeleteVersion(m.ID, 4); err != nil {
		t.Fatal(err)
	}
	if cs := comments(t, a, m.ID); cs[0].DoneIn != 3 || cs[1].DoneIn != 0 {
		t.Errorf("after deleting v4: %+v", cs)
	}
	up("yes", id2) // v5
	up("yes", "")  // v6, made from v5: deleting v5 leaves the change in v6
	if _, err := a.Store.DeleteVersion(m.ID, 5); err != nil {
		t.Fatal(err)
	}
	if cs := comments(t, a, m.ID); cs[0].DoneIn != 3 || cs[1].DoneIn != 6 {
		t.Errorf("after deleting v5: %+v", cs)
	}
}

// Comments and versions written at once: none lost, meta.json stays whole.
func TestCommentsConcurrent(t *testing.T) {
	a, app := commentApp(t)
	m := publish(t, app, "", map[string]string{"a.html": "x"})
	var wg sync.WaitGroup
	for i := range 40 {
		wg.Go(func() { a.Store.AddComment(m.ID, "", 1, store.Spot{}, fmt.Sprint(i), "local") })
		wg.Go(func() { publish(t, app, m.ID, map[string]string{"a.html": fmt.Sprint(i)}) })
	}
	wg.Wait()
	got, err := a.Store.Get(m.ID)
	if err != nil || len(got.Comments) != 40 || got.Version != 41 {
		t.Fatalf("%v: %d comments, v%d", err, len(got.Comments), got.Version)
	}
}

// A backup's comments: checked like the ones written here, and only the owner's backup brings any.
func TestImportComments(t *testing.T) {
	a, _ := commentApp(t)
	c := store.Comment{ID: "0123abcd", Version: 1, Text: "t", By: "x"}
	zipOf := func(edit func(*store.Meta)) []byte {
		return buildZip(map[string]string{badID + "/meta.json": backupMeta(badID, edit, "a.html"), badID + "/v1/a.html": "x"})
	}
	for name, edit := range map[string]func(*store.Meta){
		"repeated id":  func(m *store.Meta) { m.Comments = []store.Comment{c, c} },
		"bad id":       func(m *store.Meta) { d := c; d.ID = "../x"; m.Comments = []store.Comment{d} },
		"no version":   func(m *store.Meta) { d := c; d.Version = 7; m.Comments = []store.Comment{d} },
		"done in none": func(m *store.Meta) { d := c; d.DoneIn = 9; m.Comments = []store.Comment{d} },
		"too long": func(m *store.Meta) {
			d := c
			d.Text = strings.Repeat("x", store.CommentMaxText+1)
			m.Comments = []store.Comment{d}
		},
		"too many": func(m *store.Meta) {
			for i := range store.CommentsMax + 1 {
				d := c
				d.ID = fmt.Sprintf("%08x", i)
				m.Comments = append(m.Comments, d)
			}
		},
	} {
		z := zipOf(edit)
		if res, err := a.Store.Import(bytes.NewReader(z), int64(len(z)), true); err != nil || len(res.Added) != 0 {
			t.Errorf("%s: added %v %v", name, res, err)
		}
	}
	ok := zipOf(func(m *store.Meta) { m.Comments, m.OpenComments = []store.Comment{c}, 42 }) // a count in a backup isn't believed
	// Over HTTP from someone else: refused, nothing comes (else the owner's import of it would skip it, comments
	// and all)
	r := httptest.NewRequest("POST", "/api/import", bytes.NewReader(ok))
	r.Header.Set("Content-Type", "application/zip")
	r.Header.Set("X-Owner", "no")
	rec := httptest.NewRecorder()
	a.Handler(nil).ServeHTTP(rec, r)
	if list, _ := a.Store.List("", "", ""); rec.Code != 403 || len(list) != 0 {
		t.Fatalf("someone else: %d %s, %d imported", rec.Code, rec.Body, len(list))
	}
	// The owner's: its comments come, not the count it says
	r = httptest.NewRequest("POST", "/api/import", bytes.NewReader(ok))
	r.Header.Set("Content-Type", "application/zip")
	rec = httptest.NewRecorder()
	a.Handler(nil).ServeHTTP(rec, r)
	if got, _ := a.Store.Get(badID); rec.Code != 200 || len(comments(t, a, badID)) != 1 || got.OpenComments == 42 {
		t.Fatalf("%d %s: %+v", rec.Code, rec.Body, got)
	}
	b, _ := commentApp(t)
	if res, err := b.Store.Import(bytes.NewReader(ok), int64(len(ok)), true); err != nil || len(res.Added) != 1 || len(comments(t, b, badID)) != 1 {
		t.Errorf("the owner's backup: %v %v", res, err)
	}
	// The owner lookup failing (tailnet trouble): 503 and nothing imported, not imported without the comments
	// (a second import would skip it, and they'd be gone for good)
	d, app := commentApp(t)
	d.Owner = func(*http.Request) (bool, error) { return false, errors.New("whois: timeout") }
	r = httptest.NewRequest("POST", "/api/import", bytes.NewReader(ok))
	r.Header.Set("Content-Type", "application/zip")
	rec = httptest.NewRecorder()
	app.ServeHTTP(rec, r)
	if list, _ := d.Store.List("", "", ""); rec.Code != 503 || len(list) != 0 {
		t.Errorf("owner lookup failed: %d %s, %d imported", rec.Code, rec.Body, len(list))
	}
	// and an owner-only route says the same, not "only the owner"
	rec = httptest.NewRecorder()
	r = httptest.NewRequest("POST", "/api/artifacts/"+badID+"/comments", strings.NewReader(`{"version":1,"text":"t"}`))
	r.Header.Set("Sec-Fetch-Site", "same-origin")
	r.Header.Set("Content-Type", "application/json")
	app.ServeHTTP(rec, r)
	if rec.Code != 503 {
		t.Errorf("owner-only route while the lookup fails: %d %s", rec.Code, rec.Body)
	}
}

// MCP: get_artifact gives the open comments only, list_artifacts only their count, and resolves counts
// only for the owner's agents.
func TestCommentsOverMCP(t *testing.T) {
	a, _ := commentApp(t)
	srv := httptest.NewServer(nil)
	defer srv.Close()
	a.AppURL = srv.URL
	srv.Config.Handler = a.Handler(a.MCPHandler())
	rpc := func(sid, owner, body string) (*http.Response, string) {
		r, _ := http.NewRequest("POST", srv.URL+"/mcp", strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Accept", "application/json, text/event-stream")
		r.Header.Set("X-Owner", owner)
		r.Header.Set(ownerHeader, "1") // forged
		if sid != "" {
			r.Header.Set("Mcp-Session-Id", sid)
		}
		res, err := http.DefaultClient.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(res.Body)
		res.Body.Close()
		return res, string(b)
	}
	res, _ := rpc("", "yes", `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"t","version":"0"}}}`)
	sid := res.Header.Get("Mcp-Session-Id")
	rpc(sid, "yes", `{"jsonrpc":"2.0","method":"notifications/initialized"}`)
	m, err := a.Store.Publish(&store.Meta{Title: "t"}, func(put func(string, io.Reader) error) error { return put("a.html", strings.NewReader("x")) })
	if err != nil {
		t.Fatal(err)
	}
	a.Store.AddComment(m.ID, "", 1, store.Spot{}, "OPEN-ONE", "local")
	m, _ = a.Store.AddComment(m.ID, "", 1, store.Spot{}, "DONE-ONE", "local")
	a.Store.SetCommentDone(m.ID, m.Comments[1].ID, true)
	open := m.Comments[0].ID

	_, out := rpc(sid, "yes", `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"get_artifact","arguments":{"id":"`+m.ID+`"}}}`)
	if !strings.Contains(out, "OPEN-ONE") || strings.Contains(out, "DONE-ONE") {
		t.Errorf("get_artifact: %s", out)
	}
	_, out = rpc(sid, "yes", `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"list_artifacts","arguments":{}}}`)
	if !strings.Contains(out, `\"open_comments\":1`) || strings.Contains(out, "OPEN-ONE") {
		t.Errorf("list_artifacts: %s", out)
	}
	pub := func(n int, owner string) string {
		_, out := rpc(sid, owner, fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"method":"tools/call","params":{"name":"publish_artifact","arguments":{"id":"%s","project":"","resolves":["%s"],"files":[{"path":"a.html","content":"%d"}]}}}`, n, m.ID, open, n))
		return out
	}
	if out := pub(4, "no"); comments(t, a, m.ID)[0].DoneIn != 0 || !strings.Contains(out, `not_resolved`) {
		t.Errorf("a non-owner's agent marked it done: %s", out)
	}
	if out := pub(5, "yes"); comments(t, a, m.ID)[0].DoneIn != 3 || !strings.Contains(out, `\"resolved\":[\"`+open) {
		t.Errorf("the owner's agent: %s", out)
	}
}

// A comment on a board can say which node or edge it is about; elsewhere that is dropped, as a video's moment is
func TestCommentOnBoardNode(t *testing.T) {
	a, app := commentApp(t)
	b := publish(t, app, "", map[string]string{"b.canvas": `{"nodes":[{"id":"n1","type":"text","x":0,"y":0,"width":10,"height":10,"text":"x"}],"edges":[]}`})
	h := publish(t, app, "", map[string]string{"a.html": "x"})
	post := func(id, body string) int {
		return do(app, "POST", "/api/artifacts/"+id+"/comments", body, page...).Code
	}
	if c := post(b.ID, `{"version":1,"node":"n1","text":"大きく"}`); c != 200 {
		t.Fatalf("node: %d", c)
	}
	if c := post(b.ID, `{"version":1,"edge":"e1","text":"向きを逆に"}`); c != 200 {
		t.Fatalf("edge: %d", c)
	}
	for name, body := range map[string]string{
		"both":     `{"version":1,"node":"n1","edge":"e1","text":"x"}`,
		"too long": `{"version":1,"node":"` + strings.Repeat("a", 257) + `","text":"x"}`,
	} {
		if c := post(b.ID, body); c != 400 {
			t.Errorf("%s: %d", name, c)
		}
	}
	if cs := comments(t, a, b.ID); len(cs) != 2 || cs[0].Node != "n1" || cs[0].Edge != "" || cs[1].Edge != "e1" || cs[1].Node != "" {
		t.Fatalf("%+v", cs)
	}
	if c := post(h.ID, `{"version":1,"node":"n1","text":"x"}`); c != 200 || comments(t, a, h.ID)[0].Node != "" {
		t.Errorf("a page's comment kept a node: %d %+v", c, comments(t, a, h.ID))
	}
	// what the owner's agent reads
	rec := do(app, "GET", "/api/artifacts/"+b.ID, "")
	if !strings.Contains(rec.Body.String(), `"node":"n1"`) || !strings.Contains(rec.Body.String(), `"edge":"e1"`) {
		t.Errorf("not in the artifact: %s", rec.Body)
	}
}

// A comment sent with an id of the client's, sent again (its answer lost), is the one made: the same answer,
// nothing added or written, also once its version is deleted; with other contents, 409 and the first one's
// pictures stay. A bad id is refused before anything is written. Without one, as before.
func TestCommentClientID(t *testing.T) {
	a, app := commentApp(t)
	m := publish(t, app, "", map[string]string{"a.mp4": "x"})
	publish(t, app, m.ID, map[string]string{"a.mp4": "y"})
	pic, _ := json.Marshal([][]byte{jpegOf(8, 8)})
	add := func(body string) *httptest.ResponseRecorder {
		return do(app, "POST", "/api/artifacts/"+m.ID+"/comments", body, page...)
	}
	first := fmt.Sprintf(`{"id":"0123abcd","version":2,"at":1.5,"text":" here ","images":%s}`, pic)
	one := add(first)
	if c := comments(t, a, m.ID); one.Code != 200 || len(c) != 1 || c[0].ID != "0123abcd" || c[0].Images != 1 || c[0].Text != "here" {
		t.Fatalf("first: %d %s", one.Code, one.Body)
	}
	meta := filepath.Join(a.Store.Dir(), m.ID, "meta.json")
	os.Chtimes(meta, time.Time{}, time.Unix(1, 0))
	if two := add(first); two.Code != 200 || two.Body.String() != one.Body.String() || len(comments(t, a, m.ID)) != 1 {
		t.Errorf("again: %d %s", two.Code, two.Body)
	}
	if st, _ := os.Stat(meta); st.ModTime().Unix() != 1 {
		t.Error("written again")
	}
	other, _ := json.Marshal([][]byte{jpegOf(9, 9)})
	for _, body := range []string{
		fmt.Sprintf(`{"id":"0123abcd","version":2,"at":1.5,"text":"there","images":%s}`, pic),
		fmt.Sprintf(`{"id":"0123abcd","version":2,"at":2,"text":"here","images":%s}`, pic),
		fmt.Sprintf(`{"id":"0123abcd","version":1,"at":1.5,"text":"here","images":%s}`, pic),
		fmt.Sprintf(`{"id":"0123abcd","version":2,"at":1.5,"text":"here","images":%s}`, other),
		`{"id":"0123abcd","version":2,"at":1.5,"text":"here"}`,
	} {
		if rec := add(body); rec.Code != 409 {
			t.Errorf("%.80s: %d %s", body, rec.Code, rec.Body)
		}
	}
	if rec := do(app, "GET", "/api/artifacts/"+m.ID+"/comments/0123abcd/images/1", ""); rec.Code != 200 || !bytes.Equal(rec.Body.Bytes(), jpegOf(8, 8)) {
		t.Errorf("its picture: %d", rec.Code)
	}
	for _, id := range []string{"../../x0", "0123ABCD", "0123abc"} {
		if rec := add(fmt.Sprintf(`{"id":%q,"version":2,"text":"t","images":%s}`, id, pic)); rec.Code != 400 {
			t.Errorf("id %q: %d %s", id, rec.Code, rec.Body)
		}
	}
	if _, err := os.Stat(filepath.Join(a.Store.Dir(), "x0-1.jpg")); err == nil {
		t.Error("written outside")
	}
	if _, err := a.Store.DeleteVersion(m.ID, 2); err != nil {
		t.Fatal(err)
	}
	if rec := add(first); rec.Code != 200 || len(comments(t, a, m.ID)) != 1 {
		t.Errorf("its version deleted, again: %d %s", rec.Code, rec.Body)
	}
	if rec := add(`{"version":1,"text":"no id"}`); rec.Code != 200 || len(comments(t, a, m.ID)) != 2 {
		t.Errorf("without an id: %d %s", rec.Code, rec.Body)
	}
}

// Marked done by the owner, not by a version: it stays done when the version it was marked at is deleted or saved
// over, no version says it addressed it, and an agent told to address it is told the owner did
func TestCommentDoneByHand(t *testing.T) {
	a, app := commentApp(t)
	m := publish(t, app, "", map[string]string{"a.html": "1"})
	publish(t, app, m.ID, map[string]string{"a.html": "2"})
	c, _ := a.Store.AddComment(m.ID, "", 1, store.Spot{}, "by hand", "local")
	c, _ = a.Store.AddComment(m.ID, "", 1, store.Spot{}, "by v3", "local")
	hand, agent := c.Comments[0].ID, c.Comments[1].ID
	mark := func(id, done string) {
		t.Helper()
		if rec := do(app, "PATCH", "/api/artifacts/"+m.ID+"/comments/"+id, `{"done":`+done+`}`, page...); rec.Code != 200 {
			t.Fatal(rec.Body)
		}
	}
	is := func(when string, i, in int, hand bool) {
		t.Helper()
		if c := comments(t, a, m.ID)[i]; c.DoneIn != in || c.ByHand != hand {
			t.Errorf("%s: done in v%d, by hand %v", when, c.DoneIn, c.ByHand)
		}
	}
	mark(hand, "true")
	is("marked", 0, 2, true)
	b, ct := multipartBody(t, map[string]string{"id": m.ID, "resolves": hand + "," + agent}, map[string]string{"a.html": "3"})
	rec := post(app, b, ct)
	var out struct {
		Resolved []string
		Why      map[string]string `json:"not_resolved_why"`
	}
	json.Unmarshal(rec.Body.Bytes(), &out)
	if len(out.Resolved) != 1 || out.Resolved[0] != agent {
		t.Errorf("addressed by v3: %s", rec.Body)
	}
	if got, _ := a.Store.Get(m.ID); true {
		if done, not := store.Resolved(got, []string{hand}, 2); len(done) != 0 || !strings.Contains(notResolvedWhy(got, not, true)[hand], "owner") {
			t.Errorf("said of v2: %v %v", done, notResolvedWhy(got, not, true))
		}
	}
	mark(agent, "true") // done already, by v3: still v3's
	is("v3's, marked", 1, 3, false)
	a.Store.DeleteVersion(m.ID, 2)
	is("v2 deleted", 0, 3, true)
	a.Store.DeleteVersion(m.ID, 3) // the latest: v1 is left
	is("v3 deleted", 0, 1, true)
	is("v3 deleted, what it addressed", 1, 0, false)
	mark(hand, "false")
	is("opened again", 0, 0, false)
	// Saved over: what the versions after it addressed opens; not what the owner marked meanwhile
	publish(t, app, m.ID, map[string]string{"a.html": "4"})
	mark(hand, "true")
	b, ct = multipartBody(t, map[string]string{"id": m.ID, "base_version": "4", "over": "1"}, map[string]string{"a.html": "5"})
	if rec := post(app, b, ct, "Sec-Fetch-Site", "same-origin"); rec.Code != 200 {
		t.Fatal(rec.Body)
	}
	is("saved over", 0, 4, true)
}

// The owner's board saved over others' versions (over: the version it was made from) opens again, in the same
// write, the comments those versions addressed, not those done before it; v0.106's reopening one by one after it
// stays harmless. over is the owner's page's or app's, and needs base_version past it.
func TestSaveOverReopens(t *testing.T) {
	a, app := commentApp(t)
	board := func(s string) string {
		return `{"nodes":[{"id":"a","type":"text","x":0,"y":0,"width":260,"height":120,"text":"` + s + `"}],"edges":[]}`
	}
	m := publish(t, app, "", map[string]string{"b.canvas": board("1")})
	add := func(text string) string {
		var out struct{ Artifact store.Meta }
		json.Unmarshal(do(app, "POST", "/api/artifacts/"+m.ID+"/comments", `{"version":1,"text":"`+text+`"}`, page...).Body.Bytes(), &out)
		return out.Artifact.Comments[len(out.Artifact.Comments)-1].ID
	}
	c0, c1, c2 := add("done in v1"), add("v2's"), add("v3's")
	if rec := do(app, "PATCH", "/api/artifacts/"+m.ID+"/comments/"+c0, `{"done":true}`, page...); rec.Code != 200 {
		t.Fatal(rec.Body)
	}
	for i, c := range []string{c1, c2} { // the owner's agent, addressing them
		b, ct := form([]string{"id", m.ID, "resolves", c}, "b.canvas", board(fmt.Sprint(i+2)))
		if rec := post(app, b, ct); rec.Code != 200 {
			t.Fatal(rec.Body)
		}
	}
	save := func(over, base string, hdr ...string) *httptest.ResponseRecorder {
		b, ct := form([]string{"id", m.ID, "entry", "b.canvas", "keep_files", "true", "base_version", base, "over", over}, "b.canvas", board("mine"))
		return post(app, b, ct, hdr...)
	}
	for _, c := range []struct {
		over, base string
		hdr        []string
		want       int
	}{
		{"1", "3", nil, 403},
		{"1", "3", []string{"Sec-Fetch-Site", "same-origin", "X-Owner", "no"}, 403},
		{"3", "3", []string{"Sec-Fetch-Site", "same-origin"}, 400},
		{"x", "3", []string{"Sec-Fetch-Site", "same-origin"}, 400},
		{"1", "2", []string{"Sec-Fetch-Site", "same-origin"}, 409},
	} {
		if rec := save(c.over, c.base, c.hdr...); rec.Code != c.want {
			t.Errorf("over %s base %s %v: %d %s", c.over, c.base, c.hdr, rec.Code, rec.Body)
		}
	}
	b, ct := form([]string{"id", m.ID, "entry", "b.canvas", "keep_files", "true", "over", "1"}, "b.canvas", board("mine"))
	if rec := post(app, b, ct, appHeader, "1"); rec.Code != 400 { // without base_version
		t.Errorf("no base_version: %d %s", rec.Code, rec.Body)
	}
	rec := save("1", "3", appHeader, "1")
	var out struct{ Artifact store.Meta }
	json.Unmarshal(rec.Body.Bytes(), &out)
	done := map[string]int{}
	for _, c := range out.Artifact.Comments {
		done[c.ID] = c.DoneIn
	}
	if rec.Code != 200 || out.Artifact.Version != 4 || done[c0] != 1 || done[c1] != 0 || done[c2] != 0 {
		t.Fatalf("saved over: %d %v %s", rec.Code, done, rec.Body)
	}
	if got := comments(t, a, m.ID); got[1].DoneIn != 0 || got[2].DoneIn != 0 {
		t.Errorf("stored: %+v", got)
	}
	for _, c := range []string{c1, c2} { // what v0.106's page and app send after it
		if rec := do(app, "PATCH", "/api/artifacts/"+m.ID+"/comments/"+c, `{"done":false}`, page...); rec.Code != 200 {
			t.Errorf("reopened again: %d %s", rec.Code, rec.Body)
		}
	}
	if got := comments(t, a, m.ID); got[0].DoneIn != 1 || got[1].DoneIn != 0 || got[2].DoneIn != 0 {
		t.Errorf("after: %+v", got)
	}
}
