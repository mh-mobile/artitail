package server

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"artitail/internal/store"
)

// A bot marks the owner's comments on its own artifact done, over HTTP and MCP; another member's device doesn't,
// and why says, for each id not marked, the reason.
func TestBotResolvesOwnComments(t *testing.T) {
	a, app := botApp(t)
	pub := func(fields map[string]string, hdr ...string) map[string]any {
		t.Helper()
		body, ct := multipartBody(t, fields, map[string]string{"a.html": "x"})
		rec := post(app, body, ct, hdr...)
		var out map[string]any
		if json.Unmarshal(rec.Body.Bytes(), &out); rec.Code != 200 {
			t.Fatalf("%d %s", rec.Code, rec.Body)
		}
		return out
	}
	id := pub(map[string]string{"title": "t"}, bot1...)["artifact"].(map[string]any)["id"].(string)
	for _, c := range []string{"one", "two", "three"} {
		if _, err := a.Store.AddComment(id, "", 1, store.Spot{}, c, "local"); err != nil {
			t.Fatal(err)
		}
	}
	m, _ := a.Store.Get(id)
	c1, c2, c3 := m.Comments[0].ID, m.Comments[1].ID, m.Comments[2].ID

	// Another member's (not the owner, not a bot): nothing marked, and why
	a.Owner = func(r *http.Request) (bool, error) {
		return r.Header.Get("X-Bot") == "" && r.Header.Get("X-Member") == "", nil
	}
	out := pub(map[string]string{"id": id, "resolves": c1}, "X-Node", "n-member", "X-Member", "1")
	if fmt.Sprint(out["not_resolved"]) != "["+c1+"]" || !strings.Contains(fmt.Sprint(out["why"]), "only the owner's agents, or a bot") {
		t.Errorf("a member: %v %v", out["not_resolved"], out["why"])
	}
	// The bot, over HTTP: marked; an unknown id says so
	out = pub(map[string]string{"id": id, "resolves": c1 + ",nope"}, bot1...)
	if fmt.Sprint(out["resolved"]) != "["+c1+"]" || !strings.Contains(fmt.Sprint(out["why"]), "no comment with this id") {
		t.Errorf("the bot: %v %v", out["resolved"], out["why"])
	}
	// Again: done before
	out = pub(map[string]string{"id": id, "resolves": c1}, bot1...)
	if !strings.Contains(fmt.Sprint(out["why"]), "already addressed in v") {
		t.Errorf("again: %v", out["why"])
	}

	// The bot, over MCP
	srv := httptest.NewServer(nil)
	defer srv.Close()
	a.AppURL = srv.URL
	srv.Config.Handler = a.Handler(a.MCPHandler())
	rpc := func(sid, body string) (*http.Response, string) {
		r, _ := http.NewRequest("POST", srv.URL+"/mcp", strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Accept", "application/json, text/event-stream")
		r.Header.Set("X-Node", "n-bot1")
		r.Header.Set("X-Bot", "1")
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
	res, _ := rpc("", `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"t","version":"0"}}}`)
	sid := res.Header.Get("Mcp-Session-Id")
	rpc(sid, `{"jsonrpc":"2.0","method":"notifications/initialized"}`)
	_, text := rpc(sid, fmt.Sprintf(`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"publish_artifact","arguments":{"id":"%s","project":"","resolves":["%s","%s"],"files":[{"path":"a.html","content":"y"}]}}}`, id, c2, c3))
	if cs := comments(t, a, id); cs[1].DoneIn == 0 || cs[2].DoneIn == 0 {
		t.Errorf("over MCP: %+v %s", cs, text)
	}
}
