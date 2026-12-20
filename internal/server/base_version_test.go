package server

import (
	"bytes"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"strings"
	"testing"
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
		if rec := post(app, b, ct, "Idempotency-Key", "k-"+name); rec.Code != 400 || !strings.Contains(rec.Body.String(), "with other contents") {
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
