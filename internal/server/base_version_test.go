package server

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"artitail/internal/store"
)

// A new version made from an older one than the latest (base_version) is refused, over MCP and HTTP, and
// nothing is published; from the latest, or without base_version, it is.
func TestBaseVersion(t *testing.T) {
	a, app, _ := newTestApp(t)
	cs := mcpClient(t, a)
	pub := func(args map[string]any) (PublishOut, string, bool) {
		t.Helper()
		args["project"] = ""
		args["files"] = []map[string]any{{"path": "index.html", "content": "x"}}
		text, isErr := call(t, cs, "publish_artifact", args)
		var out PublishOut
		json.Unmarshal([]byte(text), &out)
		return out, text, isErr
	}
	v1, _, _ := pub(map[string]any{"title": "t"})
	if out, text, isErr := pub(map[string]any{"id": v1.ID, "base_version": 1}); isErr || out.Version != 2 {
		t.Fatalf("from the latest: %s", text)
	}
	if _, text, isErr := pub(map[string]any{"id": v1.ID, "base_version": 1}); !isErr || !strings.Contains(text, "the latest is v2") {
		t.Errorf("from v1 after v2: %v %s", isErr, text)
	}
	httpPub := func(base string) (int, string) {
		var b bytes.Buffer
		mw := multipart.NewWriter(&b)
		mw.WriteField("id", v1.ID)
		mw.WriteField("base_version", base)
		w, _ := mw.CreateFormFile("file", "index.html")
		w.Write([]byte("y"))
		mw.Close()
		rec := post(app, &b, mw.FormDataContentType())
		return rec.Code, rec.Body.String()
	}
	if code, body := httpPub("1"); code != 409 || !strings.Contains(body, "base_version") {
		t.Errorf("HTTP from v1 after v2: %d %s", code, body)
	}
	if code, body := httpPub("x"); code != 400 {
		t.Errorf("HTTP base_version x: %d %s", code, body)
	}
	if m, _ := a.Store.Get(v1.ID); m.Version != 2 {
		t.Fatalf("published while refused: v%d", m.Version)
	}
	if code, body := httpPub("2"); code != 200 {
		t.Errorf("HTTP from the latest: %d %s", code, body)
	}
	if out, text, isErr := pub(map[string]any{"id": v1.ID}); isErr || out.Version != 4 { // not checked without it
		t.Errorf("without base_version: %s", text)
	}
	// The latest deleted by the owner: a change made from it is refused too
	if _, err := a.Store.DeleteVersion(v1.ID, 4); err != nil {
		t.Fatal(err)
	}
	if _, text, isErr := pub(map[string]any{"id": v1.ID, "base_version": 4}); !isErr || !strings.Contains(text, "the latest is v3") {
		t.Errorf("from deleted v4: %v %s", isErr, text)
	}
	if _, text, isErr := pub(map[string]any{"id": v1.ID, "base_version": -1}); !isErr || !strings.Contains(text, "a version number") {
		t.Errorf("base_version -1: %v %s", isErr, text)
	}
}

// request_id (MCP) and Idempotency-Key (HTTP, whose id comes with the files) get the first publish's answer.
func TestRequestIDOverMCPAndHTTP(t *testing.T) {
	a, app, _ := newTestApp(t)
	cs := mcpClient(t, a)
	pub := func(args map[string]any) PublishOut {
		t.Helper()
		args["project"] = ""
		args["files"] = []map[string]any{{"path": "index.html", "content": "x"}}
		text, isErr := call(t, cs, "publish_artifact", args)
		var out PublishOut
		if json.Unmarshal([]byte(text), &out); isErr {
			t.Fatalf("%s", text)
		}
		return out
	}
	v1 := pub(map[string]any{"title": "t", "request_id": "a"})
	if again := pub(map[string]any{"title": "t", "request_id": "a"}); again.ID != v1.ID || again.Version != 1 {
		t.Errorf("MCP again: %+v", again)
	}
	httpPub := func() string {
		var b bytes.Buffer
		mw := multipart.NewWriter(&b)
		mw.WriteField("id", v1.ID)
		w, _ := mw.CreateFormFile("file", "index.html")
		w.Write([]byte("y"))
		mw.Close()
		rec := post(app, &b, mw.FormDataContentType(), "Idempotency-Key", "b")
		return fmt.Sprint(rec.Code, " ", strings.Contains(rec.Body.String(), `"version":2`))
	}
	if first, again := httpPub(), httpPub(); first != "200 true" || again != "200 true" {
		t.Errorf("HTTP: %s, again %s", first, again)
	}
	if m, _ := a.Store.Get(v1.ID); m.Version != 2 {
		t.Errorf("v%d", m.Version)
	}
	// The same id with other contents is another publish: refused, not answered as if it were made
	if text, isErr := call(t, cs, "publish_artifact", map[string]any{"title": "t", "project": "", "request_id": "a", "files": []map[string]any{{"path": "index.html", "content": "other"}}}); !isErr || !strings.Contains(text, v1.ID+" v1 with other contents") {
		t.Errorf("MCP, a with another page: %v %s", isErr, text)
	}
	for name, c := range map[string][2]map[string]string{"file": {{"title": "one"}, {"index.html": "2"}}, "title": {{"title": "two"}, {"index.html": "1"}}, "name": {{"title": "one"}, {"a.html": "1"}}} {
		b, ct := multipartBody(t, map[string]string{"title": "one"}, map[string]string{"index.html": "1"})
		if rec := post(app, b, ct, "Idempotency-Key", "k-"+name); rec.Code != 200 {
			t.Fatalf("%d %s", rec.Code, rec.Body)
		}
		b, ct = multipartBody(t, c[0], c[1])
		if rec := post(app, b, ct, "Idempotency-Key", "k-"+name); rec.Code != 400 || !strings.Contains(rec.Body.String(), "違う中身が送られました。公開していません") {
			t.Errorf("HTTP, another %s: %d %s", name, rec.Code, rec.Body)
		}
	}
	// A key that made a new artifact, sent again with another's id: refused, not that artifact's answer
	b, ct := multipartBody(t, map[string]string{"title": "new"}, map[string]string{"index.html": "z"})
	if rec := post(app, b, ct, "Idempotency-Key", "c"); rec.Code != 200 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	b, ct = multipartBody(t, map[string]string{"id": v1.ID}, map[string]string{"index.html": "w"})
	if rec := post(app, b, ct, "Idempotency-Key", "c"); rec.Code != 400 || !strings.Contains(rec.Body.String(), "request_id") {
		t.Errorf("reused for another: %d %s", rec.Code, rec.Body)
	}
	if m, _ := a.Store.Get(v1.ID); m.Version != 2 {
		t.Errorf("published: v%d", m.Version)
	}
}

// A retry after a newer version gets the first answer's version, entry, dropped and resolved, over MCP and HTTP;
// over HTTP version says which it made, and its artifact is as that version left it for an agent (as v0.106
// answered), the one there is now for the page and the app, anyone's (their latest never goes back).
func TestRetryAnswersWhatItMade(t *testing.T) {
	a, app, _ := newTestApp(t)
	a.Owner = theOwner
	cs := mcpClient(t, a)
	m := publish(t, app, "", map[string]string{"index.html": "1", "a.css": "x"})
	comment := func() string {
		rec := do(app, "POST", "/api/artifacts/"+m.ID+"/comments", `{"version":1,"text":"fix"}`, page...)
		var out struct{ Artifact store.Meta }
		json.Unmarshal(rec.Body.Bytes(), &out)
		return out.Artifact.Comments[len(out.Artifact.Comments)-1].ID
	}
	c1 := comment()
	mcpPub := func() PublishOut {
		t.Helper()
		text, isErr := call(t, cs, "publish_artifact", map[string]any{"id": m.ID, "project": "", "request_id": "r", "resolves": []string{c1}, "files": []map[string]any{{"path": "index.html", "content": "2"}}})
		var out PublishOut
		if json.Unmarshal([]byte(text), &out); isErr {
			t.Fatal(text)
		}
		return out
	}
	first := mcpPub()
	publish(t, app, m.ID, map[string]string{"index.html": "3"})
	if again := mcpPub(); first.Version != 2 || fmt.Sprint(again) != fmt.Sprint(first) || len(first.Dropped) != 1 || len(first.Resolved) != 1 {
		t.Errorf("MCP again: %+v, first %+v", again, first)
	}
	c2 := comment()
	httpPub := func(hdr ...string) map[string]json.RawMessage {
		b, ct := form([]string{"id", m.ID, "resolves", c2}, "index.html", "4")
		rec := post(app, b, ct, append(hdr, "Idempotency-Key", "k")...)
		var out map[string]json.RawMessage
		if json.Unmarshal(rec.Body.Bytes(), &out); rec.Code != 200 {
			t.Fatalf("%d %s", rec.Code, rec.Body)
		}
		return out
	}
	one := httpPub()
	publish(t, app, m.ID, map[string]string{"index.html": "5", "b.css": "y"})
	two, page := httpPub(), httpPub("Sec-Fetch-Site", "same-origin")
	var then, now struct{ Version int }
	json.Unmarshal(two["artifact"], &then)
	json.Unmarshal(page["artifact"], &now)
	for _, k := range []string{"version", "entry_url", "dropped", "resolved"} {
		if string(one[k]) != string(two[k]) || string(one[k]) != string(page[k]) {
			t.Errorf("%s: %s and %s, first %s", k, two[k], page[k], one[k])
		}
	}
	if string(one["version"]) != "4" || then.Version != 4 || now.Version != 5 || !strings.Contains(string(one["entry_url"]), "/v4/") {
		t.Errorf("made %s, artifact v%d (the page's v%d), %s", one["version"], then.Version, now.Version, one["entry_url"])
	}
	a.Owner = func(*http.Request) (bool, error) { return false, nil }
	other := httpPub("Sec-Fetch-Site", "same-origin")
	if json.Unmarshal(other["artifact"], &now); string(other["version"]) != "4" || now.Version != 5 {
		t.Errorf("the page of someone not the owner: made %s, artifact v%d", other["version"], now.Version)
	}
	a.Owner = theOwner
	// The keys stay in meta.json: not in what the API and MCP send
	said := do(app, "GET", "/api/artifacts/"+m.ID, "").Body.String() + do(app, "GET", "/api/artifacts", "").Body.String()
	for tool, args := range map[string]map[string]any{"get_artifact": {"id": m.ID}, "list_artifacts": {}} {
		text, _ := call(t, cs, tool, args)
		said += text
	}
	for _, k := range []string{"r", "k"} {
		if h := sha256.Sum256([]byte("\x00" + k)); strings.Contains(said, hex.EncodeToString(h[:])) || strings.Contains(said, `"requests"`) {
			t.Errorf("key %s sent", k)
		}
	}
}

// What a key published was deleted since: the page's or the app's retry is told it's gone (410), and nothing is
// published, also after a restart; an agent's (curl, MCP) publishes again, as before. While the tailnet can't say
// whether it's the owner, the page's retry is told to wait (503), not taken for an agent's.
func TestRetryOfDeletedFromThePageIsGone(t *testing.T) {
	a, app, _ := newTestApp(t)
	a.Owner = theOwner
	m := publish(t, app, "", map[string]string{"index.html": "1"})
	up := func(app http.Handler, key string, hdr ...string) *httptest.ResponseRecorder {
		b, ct := form([]string{"id", m.ID}, "index.html", key)
		return post(app, b, ct, append([]string{"Idempotency-Key", key}, hdr...)...)
	}
	for _, c := range []struct {
		key string
		hdr []string
	}{{"page", []string{"Sec-Fetch-Site", "same-origin"}}, {"app", []string{appHeader, "1"}}, {"curl", nil}} {
		if rec := up(app, c.key, c.hdr...); rec.Code != 200 {
			t.Fatalf("%s: %d %s", c.key, rec.Code, rec.Body)
		}
		got, _ := a.Store.Get(m.ID)
		if _, err := a.Store.DeleteVersion(m.ID, got.Version); err != nil {
			t.Fatal(err)
		}
		rec := up(app, c.key, append(c.hdr, "Accept-Language", "en")...)
		if c.hdr == nil {
			if rec.Code != 200 {
				t.Errorf("curl again: %d %s", rec.Code, rec.Body)
			}
			continue
		}
		if rec.Code != 410 || !strings.Contains(rec.Body.String(), "deleted since") {
			t.Errorf("%s again: %d %s", c.key, rec.Code, rec.Body)
		}
	}
	s, err := store.NewStore(a.Store.Dir()) // a restart
	if err != nil {
		t.Fatal(err)
	}
	b := &App{Store: s, AppURL: a.AppURL, FilesURL: a.FilesURL, Owner: theOwner}
	if rec := up(b.Handler(nil), "page", "Sec-Fetch-Site", "same-origin"); rec.Code != 410 || !strings.Contains(rec.Body.String(), "削除されています") {
		t.Errorf("after a restart: %d %s", rec.Code, rec.Body)
	}
	if got, _ := s.Get(m.ID); got.Version != 5 || len(got.Versions) != 2 {
		t.Errorf("published: v%d, %d versions", got.Version, len(got.Versions))
	}
	b.Owner = func(*http.Request) (bool, error) { return false, errors.New("tailnet down") }
	if rec := up(b.Handler(nil), "page", "Sec-Fetch-Site", "same-origin"); rec.Code != 503 {
		t.Errorf("owner unknown: %d %s", rec.Code, rec.Body)
	}
	if rec := up(b.Handler(nil), "", "Sec-Fetch-Site", "same-origin"); rec.Code != 503 { // without a key too: it would be taken for an agent's
		t.Errorf("owner unknown, no key: %d %s", rec.Code, rec.Body)
	}
}

// An upload's files in another order are the same request (the app sends them from a dictionary): replayed; other
// contents, or a field changed, are another.
func TestRequestSumIgnoresFileOrder(t *testing.T) {
	_, app, _ := newTestApp(t)
	up := func(fields []string, files ...string) int {
		b, ct := form(fields, files...)
		return post(app, b, ct, "Idempotency-Key", "k").Code
	}
	if up([]string{"title", "t"}, "a.html", "1", "b.png", "2", "c/d.txt", "3") != 200 {
		t.Fatal("first")
	}
	if c := up([]string{"title", "t"}, "c/d.txt", "3", "a.html", "1", "b.png", "2"); c != 200 {
		t.Errorf("files in another order: %d", c)
	}
	for _, c := range []struct {
		fields []string
		files  []string
	}{
		{[]string{"title", "t"}, []string{"b.png", "2", "a.html", "1"}},
		{[]string{"title", "t"}, []string{"b.png", "2", "a.html", "x", "c/d.txt", "3"}},
		{[]string{"title", "t", "tags", "x"}, []string{"a.html", "1", "b.png", "2", "c/d.txt", "3"}},
	} {
		if code := up(c.fields, c.files...); code != 400 {
			t.Errorf("%v %v: %d", c.fields, c.files, code)
		}
	}
	var list struct{ Artifacts []json.RawMessage }
	if json.Unmarshal(do(app, "GET", "/api/artifacts", "").Body.Bytes(), &list); len(list.Artifacts) != 1 {
		t.Errorf("%d artifacts", len(list.Artifacts))
	}
}
