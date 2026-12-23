package server

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"artitail/internal/store"
)

// A bot's artifacts are bounded on the disk (store's botQuota: TestBotQuota there) and in one upload
// (botUploadMax); a person's aren't.
func TestBotLimits(t *testing.T) {
	defer func(u int64) { botUploadMax = u }(botUploadMax)
	botUploadMax = 1000
	a, app := botApp(t)
	up := func(files map[string]string, hdr ...string) int {
		body, ct := multipartBody(t, nil, files)
		return post(app, body, ct, hdr...).Code
	}
	if c := up(map[string]string{"a.html": strings.Repeat("x", 1200)}, bot1...); c != 413 {
		t.Errorf("a bot's upload over botUploadMax: %d", c)
	}
	if c := up(map[string]string{"a.html": strings.Repeat("x", 600)}, bot1...); c != 200 {
		t.Errorf("a bot's first: %d", c)
	}
	if c := up(map[string]string{"a.html": strings.Repeat("x", 600)}, bot1...); c != 200 {
		t.Errorf("a bot's second: %d", c)
	}
	// Past the quota (4 GB): a sparse file takes no room on the disk, and counts as its size
	l, _ := a.Store.List("", "", "")
	pad := filepath.Join(a.Store.Dir(), l[0].ID, "pad")
	if err := os.WriteFile(pad, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(pad, 4<<30); err != nil {
		t.Fatal(err)
	}
	if c := up(map[string]string{"a.html": "x"}, bot1...); c != 507 {
		t.Errorf("a bot over its quota: %d", c)
	}
	bot := mcpClient(t, a, bot1...)
	if text, isErr := call(t, bot, "publish_artifact", map[string]any{"title": "t", "project": "", "files": []map[string]any{{"path": "a.html", "content": "x"}}}); !isErr || text != store.ErrBotFull.Error() {
		t.Errorf("over MCP: %v %s", isErr, text)
	}
	if c := up(map[string]string{"a.html": "x"}, bot2...); c != 200 {
		t.Errorf("another bot: %d", c)
	}
	if c := up(map[string]string{"a.html": strings.Repeat("x", 2000)}); c != 200 {
		t.Errorf("a person: %d", c)
	}
}

// Bots together hold one upload slot and two MCP calls at a time: a person still gets the other upload slot,
// and their MCP calls don't wait on bots'.
func TestBotsTakeTurns(t *testing.T) {
	defer func(d time.Duration) { uploadWait = d }(uploadWait)
	uploadWait = 100 * time.Millisecond
	a, app := botApp(t)
	botUploadSem <- struct{}{}
	for range cap(botMCPSem) {
		botMCPSem <- struct{}{}
	}
	defer func() {
		<-botUploadSem
		for len(botMCPSem) > 0 {
			<-botMCPSem
		}
	}()
	body, ct := multipartBody(t, nil, map[string]string{"a.html": "x"})
	if rec := post(app, body, ct, bot1...); rec.Code != 503 || !strings.Contains(rec.Body.String(), "もう一度") {
		t.Errorf("a bot's upload: %d %s", rec.Code, rec.Body)
	}
	body, ct = multipartBody(t, nil, map[string]string{"a.html": "x"})
	if rec := post(app, body, ct); rec.Code != 200 {
		t.Errorf("a person's upload: %d %s", rec.Code, rec.Body)
	}
	if rec := do(a.Handler(a.MCPHandler()), "POST", "/mcp", `{}`, append([]string{"Content-Type", "application/json"}, bot1...)...); rec.Code != 503 {
		t.Errorf("a bot's MCP call: %d %s", rec.Code, rec.Body)
	}
	if _, isErr := call(t, mcpClient(t, a), "list_artifacts", map[string]any{}); isErr {
		t.Error("a person's MCP call")
	}
}

// A small body (JSON, an MCP call) that stops coming is dropped after bodyWait, answered 408 (not refused: the page sends
// a comment again with its id); once read, the deadline is lifted (by net/http, readBy), so a handler that works on
// (Ask) keeps its request.
func TestBodyWait(t *testing.T) {
	defer func(d, m time.Duration) { bodyWait, mcpBodyWait = d, m }(bodyWait, mcpBodyWait)
	bodyWait, mcpBodyWait = 200*time.Millisecond, 200*time.Millisecond
	a, _, _ := newTestApp(t)
	srv := httptest.NewServer(a.Handler(a.MCPHandler()))
	defer srv.Close()
	for _, path := range []string{"/api/artifacts/0123456789ab", "/mcp"} {
		c, err := net.Dial("tcp", srv.Listener.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		method := map[bool]string{true: "PATCH", false: "POST"}[path != "/mcp"]
		fmt.Fprintf(c, "%s %s HTTP/1.1\r\nHost: example.com\r\nSec-Fetch-Site: same-origin\r\nContent-Type: application/json\r\nAccept: application/json, text/event-stream\r\nContent-Length: 1000\r\n\r\n{\"ti", method, path)
		c.SetReadDeadline(time.Now().Add(5 * time.Second))
		start := time.Now()
		line, _ := bufio.NewReader(c).ReadString('\n')
		if d := time.Since(start); d > 3*time.Second || !strings.Contains(line, " 408 ") {
			t.Errorf("%s: a stalled body held on for %v (%q)", path, d, line)
		}
		c.Close()
	}
	worked := make(chan error, 1)
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var v struct{}
		if decodeBody(w, r, &v) {
			time.Sleep(3 * bodyWait)
			worked <- r.Context().Err()
		}
	}))
	defer slow.Close()
	res, err := http.Post(slow.URL, "application/json", strings.NewReader("{}"))
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if err := <-worked; err != nil {
		t.Errorf("the request was cancelled past bodyWait: %v", err)
	}
}

// A bot's GET /mcp (a stream, which stateless MCP doesn't keep) is answered at once: it holds no bot's turn.
func TestBotMCPStreamHoldsNoTurn(t *testing.T) {
	a, _ := botApp(t)
	srv := httptest.NewServer(a.Handler(a.MCPHandler()))
	defer srv.Close()
	r, _ := http.NewRequest("GET", srv.URL+"/mcp", nil)
	r.Header.Set("Accept", "text/event-stream")
	for i := 0; i+1 < len(bot1); i += 2 {
		r.Header.Set(bot1[i], bot1[i+1])
	}
	c := http.Client{Timeout: 3 * time.Second}
	res, err := c.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode < 300 || len(botMCPSem) != 0 {
		t.Errorf("%d, %d turns held", res.StatusCode, len(botMCPSem))
	}
}

// A failed device lookup (no node) gets 503 "try again" on the app and files hosts, MCP included: not a bot's
// empty list, quota or mark, which a person would get.
func TestUnknownDeviceTriesAgain(t *testing.T) {
	a, app := botApp(t)
	a.FilesNode = a.Node
	m := publish(t, app, "", map[string]string{"a.html": "x"})
	lost := []string{"X-Bot", "1"} // a bot's header with no node: what botOf gives for no WhoIs answer
	body, ct := multipartBody(t, nil, map[string]string{"b.html": "y"})
	for _, rec := range []*httptest.ResponseRecorder{
		do(app, "GET", "/api/artifacts", "", lost...),
		post(app, body, ct, lost...),
		do(a.FilesHandler(), "GET", "/"+m.ID+"/v1/a.html", "", lost...),
	} {
		if rec.Code != http.StatusServiceUnavailable || !strings.Contains(rec.Body.String(), "もう一度") || rec.Header().Get("Retry-After") == "" {
			t.Errorf("%d %q", rec.Code, rec.Body.String())
		}
	}
	// Read by the app's page, on the other host: the reason, not "no answer"
	if rec := do(a.FilesHandler(), "GET", "/"+m.ID+"/v1/a.html", "", append(lost, "Origin", a.AppURL)...); a.AppURL == "" || rec.Code != 503 || rec.Header().Get("Access-Control-Allow-Origin") != a.AppURL {
		t.Errorf("for the page at %q: %d %v", a.AppURL, rec.Code, rec.Header())
	}
	mcp := do(a.Handler(a.MCPHandler()), "POST", "/mcp", `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`, append(lost, "Content-Type", "application/json", "Accept", "application/json, text/event-stream")...)
	if mcp.Code != http.StatusServiceUnavailable {
		t.Errorf("mcp: %d", mcp.Code)
	}
	if _, err := a.Store.Publish(&store.Meta{Title: "t", Bot: true}, func(put func(string, io.Reader) error) error {
		return put("a.html", strings.NewReader("x"))
	}); err != store.ErrWhoIs {
		t.Errorf("the store took a bot's publish with no creator: %v", err)
	}
	if rec := do(app, "GET", "/api/artifacts", "", bot1...); rec.Code != http.StatusOK {
		t.Errorf("a bot: %d", rec.Code)
	}
	// The page still loads: a home-screen app has no reload, and its own retry runs on the API's 503
	for _, p := range []string{"/", "/manifest.webmanifest"} {
		if rec := do(app, "GET", p, "", lost...); rec.Code != http.StatusOK {
			t.Errorf("%s: %d", p, rec.Code)
		}
	}
}

// Only the page's own routes are let through as the page: a GET route added later outside /api/ (an export, say)
// is refused to a bot and to a device that can't be told, as the API is.
func TestOnlyPageRoutesPass(t *testing.T) {
	a, _ := botApp(t)
	mux := http.NewServeMux()
	a.uiRoutes(mux)
	mux.HandleFunc("GET /export.zip", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("everything")) })
	h := a.botGuard(mux)
	for _, hdr := range [][]string{bot1, {"X-Bot", "1"}} {
		if rec := do(h, "GET", "/export.zip", "", hdr...); rec.Code == http.StatusOK {
			t.Errorf("%v: a new GET route let through: %d %s", hdr, rec.Code, rec.Body)
		}
		for _, p := range pageRoutes {
			if rec := do(h, "GET", strings.TrimPrefix(strings.ReplaceAll(p, "{$}", ""), "GET "), "", hdr...); rec.Code != http.StatusOK {
				t.Errorf("%v %s: %d", hdr, p, rec.Code)
			}
		}
	}
}

// A request is one device throughout: a lookup after botGuard's that fails (the tailnet stopped answering
// just then) doesn't make a person a bot halfway.
func TestOneLookupPerRequest(t *testing.T) {
	a, _ := botApp(t)
	a.Node = func(r *http.Request) (string, bool) {
		if r.Header.Get("X-Looked") != "" {
			return "", true // what botOf gives for no answer
		}
		r.Header.Set("X-Looked", "1")
		return "n-me", false
	}
	app := a.Handler(nil)
	body, ct := multipartBody(t, nil, map[string]string{"a.html": "x"})
	if rec := post(app, body, ct); rec.Code != http.StatusOK {
		t.Errorf("upload: %d %s", rec.Code, rec.Body)
	}
	var l ListOut
	text, _ := call(t, mcpClient(t, a), "list_artifacts", map[string]any{})
	if json.Unmarshal([]byte(text), &l); len(l.Artifacts) != 1 {
		t.Errorf("list: %s", text)
	}
}
