package server

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"artitail/internal/store"
	"tailscale.com/client/local"
)

// While the tailnet can't say whether a request is the owner's: 503 "try again" where the answer turns on it (a
// publish, MCP, whether AI に聞く is theirs), and nothing done; the same request goes through once it can. Not "you
// aren't the owner": resolves would mark nothing, an agent's subscription would end, and the page and the app would
// keep it.
func TestOwnerNotTold(t *testing.T) {
	a, _ := commentApp(t)
	var down error
	a.Owner, a.Ask = func(*http.Request) (bool, error) { return down == nil, down }, NewAsker("", t.TempDir())
	app := a.Handler(a.MCPHandler())
	m := publish(t, app, "", map[string]string{"a.html": "x"})
	m, err := a.Store.AddComment(m.ID, "", 1, store.Spot{}, "c", "local")
	if err != nil {
		t.Fatal(err)
	}
	up := func(hdr ...string) *httptest.ResponseRecorder {
		b, ct := form([]string{"id", m.ID, "resolves", m.Comments[0].ID}, "a.html", "2")
		return post(app, b, ct, hdr...)
	}
	mcp := []string{"Content-Type", "application/json", "Accept", "application/json, text/event-stream"}
	ask := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"wait_for_comments","arguments":{"timeout":1}}}`
	down = errors.New("whois: timeout")
	for what, rec := range map[string]*httptest.ResponseRecorder{
		"an agent's upload": up(),
		"the page's":        up("Sec-Fetch-Site", "same-origin"),
		"MCP":               do(app, "POST", "/mcp", ask, mcp...),
		"GET /api/ask":      do(app, "GET", "/api/ask", ""),
	} {
		if rec.Code != 503 || rec.Header().Get("Retry-After") == "" || cjk.MatchString(rec.Body.String()) == (what == "MCP") {
			t.Errorf("%s: %d %q", what, rec.Code, rec.Body)
		}
	}
	if got, _ := a.Store.Get(m.ID); got.Version != 1 || len(store.OpenComments(got)) != 1 {
		t.Errorf("published meanwhile: v%d, %d open", got.Version, len(store.OpenComments(got)))
	}
	down = nil
	if rec := up(); rec.Code != 200 {
		t.Errorf("told again: %d %s", rec.Code, rec.Body)
	}
	if got, _ := a.Store.Get(m.ID); got.Version != 2 || len(store.OpenComments(got)) != 0 {
		t.Errorf("told again: v%d, %d open", got.Version, len(store.OpenComments(got)))
	}
}

// The store's own "can't tell which device" is that 503 too, not a 400 (the page and the app forget a send refused)
func TestStoreCantTellIs503(t *testing.T) {
	a, _, _ := newTestApp(t)
	rec := httptest.NewRecorder()
	a.httpErr(rec, httptest.NewRequest("POST", "/api/artifacts", nil), store.ErrWhoIs)
	if rec.Code != 503 || rec.Header().Get("Retry-After") == "" {
		t.Errorf("%d %v", rec.Code, rec.Header())
	}
}

// The other devices' tags not read is an error, not none: the policy would leave those devices out
func TestPeerTagsNotRead(t *testing.T) {
	lc := &local.Client{Dial: func(context.Context, string, string) (net.Conn, error) { return nil, errors.New("no answer") }}
	if tags, err := PeerTags(t.Context(), lc); err == nil {
		t.Errorf("%v, no error", tags)
	}
}

// What a person can meet on the page is in their language, the header by its name over HTTP; the latest deleted
// elsewhere isn't called a newer version
func TestWordsOfRefusals(t *testing.T) {
	a, app, _ := newTestApp(t)
	a.Owner = theOwner
	up := func(key, text string) *httptest.ResponseRecorder {
		b, ct := form([]string{"title", "t"}, "a.html", text)
		return post(app, b, ct, "Sec-Fetch-Site", "same-origin", "Idempotency-Key", key, "Accept-Language", "ja")
	}
	up("k", "1")
	for _, rec := range []*httptest.ResponseRecorder{up("k", "2"), up(strings.Repeat("k", 201), "1")} {
		if s := rec.Body.String(); rec.Code != 400 || !cjk.MatchString(s) || !strings.Contains(s, "Idempotency-Key") {
			t.Errorf("%d %s", rec.Code, s)
		}
	}
	m := publish(t, app, "", map[string]string{"a.html": "1"})
	publish(t, app, m.ID, map[string]string{"a.html": "2"})
	if _, err := a.Store.DeleteVersion(m.ID, 2); err != nil {
		t.Fatal(err)
	}
	for _, rec := range []*httptest.ResponseRecorder{ // both devices still show v2
		do(app, "PATCH", "/api/artifacts/"+m.ID+"/done", `{"done":true,"latest":2}`, page...),
		do(app, "DELETE", "/api/artifacts/"+m.ID+"?latest=2", "", page...),
	} {
		if rec.Code != 409 || !strings.Contains(rec.Body.String(), "削除され") {
			t.Errorf("%d %s", rec.Code, rec.Body)
		}
	}
}

// PATCH's body naming another artifact than its path is refused, not taken for the path's
func TestPatchOfAnotherID(t *testing.T) {
	a, app, _ := newTestApp(t)
	m := publish(t, app, "", map[string]string{"a.html": "1"})
	if rec := do(app, "PATCH", "/api/artifacts/"+m.ID, `{"id":"other","title":"x"}`, page...); rec.Code != 400 {
		t.Errorf("another's id: %d", rec.Code)
	}
	if rec := do(app, "PATCH", "/api/artifacts/"+m.ID, `{"id":"`+m.ID+`","title":"x"}`, page...); rec.Code != 200 {
		t.Errorf("its own: %d %s", rec.Code, rec.Body)
	}
	if got, _ := a.Store.Get(m.ID); got.Title != "x" {
		t.Errorf("title %q", got.Title)
	}
}

// Which claude answers, or why none does, is in the log
func TestClaudeFoundIsLogged(t *testing.T) {
	buf := captureLog(t)
	bin := filepath.Join(t.TempDir(), "claude")
	NewAsker(bin, t.TempDir())
	if !strings.Contains(buf.String(), bin) || !strings.Contains(buf.String(), "can't be run") {
		t.Errorf("a wrong -claude: %q", buf)
	}
	buf.Reset()
	if err := os.WriteFile(bin, nil, 0o755); err != nil {
		t.Fatal(err)
	}
	if NewAsker(bin, t.TempDir()); !strings.Contains(buf.String(), "claude at") {
		t.Errorf("found: %q", buf)
	}
}
