package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Identity comes from the server (WhoIs), per request, and can't be forged by clients.
func TestCreatedByNotForgeable(t *testing.T) {
	a, _, _ := newTestApp(t)
	a.who = func(r *http.Request) string { return "node-" + r.Header.Get("X-Test-User") }
	srv := httptest.NewServer(nil)
	defer srv.Close()
	a.appURL = srv.URL
	srv.Config.Handler = a.Handler(a.MCPHandler())

	rpc := func(sid, user, body string) (*http.Response, string) {
		r, _ := http.NewRequest("POST", srv.URL+"/mcp", strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Accept", "application/json, text/event-stream")
		r.Header.Set("X-Test-User", user)
		r.Header.Set(whoHeader, "attacker") // forged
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
	res, _ := rpc("", "a", `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"t","version":"0"}}}`)
	sid := res.Header.Get("Mcp-Session-Id")
	rpc(sid, "a", `{"jsonrpc":"2.0","method":"notifications/initialized"}`)
	_, out := rpc(sid, "alice", `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"publish_artifact","arguments":{"title":"x","project":"","files":[{"path":"index.html","content":"1"}]}}}`)
	i := strings.Index(out, `\"id\":\"`)
	if i < 0 {
		t.Fatalf("publish: %s", out)
	}
	id := out[i+9 : i+21]
	rpc(sid, "bob", `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"publish_artifact","arguments":{"id":"`+id+`","project":"","files":[{"path":"index.html","content":"2"}]}}}`)
	m, err := a.store.Get(id)
	if err != nil {
		t.Fatal(err)
	}
	v1, _ := m.At(1)
	v2, _ := m.At(2)
	if v1.CreatedBy != "node-alice" || v2.CreatedBy != "node-bob" || m.CreatedBy != v2.CreatedBy {
		t.Fatalf("created_by: v1=%q v2=%q latest=%q", v1.CreatedBy, v2.CreatedBy, m.CreatedBy)
	}
	// update_artifact: tags replaced, title kept, no new version
	rpc(sid, "a", `{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"update_artifact","arguments":{"id":"`+id+`","tags":["p","q"]}}}`)
	if m, _ := a.store.Get(id); m.Title != "x" || strings.Join(m.Tags, ",") != "p,q" || m.Version != 2 {
		t.Fatalf("update_artifact: %+v", m)
	}

	// Multipart uploads can't set it either.
	body, ct := multipartBody(t, map[string]string{"created_by": "attacker"}, map[string]string{"index.html": "x"})
	r, _ := http.NewRequest("POST", srv.URL+"/api/artifacts", body)
	r.Header.Set("Content-Type", ct)
	r.Header.Set("X-Test-User", "carol")
	res, err = http.DefaultClient.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(res.Body)
	if !strings.Contains(string(b), `"created_by":"node-carol"`) {
		t.Fatalf("upload created_by: %s", b)
	}
}
