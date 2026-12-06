package main

import (
	"bufio"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"syscall"
	"testing"
	"time"
)

// A bot's artifacts are bounded on the disk (botQuota) and in one upload (botUploadMax); a person's aren't.
func TestBotLimits(t *testing.T) {
	defer func(q, u int64) { botQuota, botUploadMax = q, u }(botQuota, botUploadMax)
	botQuota, botUploadMax = 1500, 1000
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
	if c := up(map[string]string{"a.html": strings.Repeat("x", 600)}, bot1...); c != 200 { // past 1500, with the meta.json files
		t.Errorf("a bot's second: %d", c)
	}
	if c := up(map[string]string{"a.html": "x"}, bot1...); c != 507 {
		t.Errorf("a bot over its quota: %d", c)
	}
	bot := mcpClient(t, a, bot1...)
	if text, isErr := call(t, bot, "publish_artifact", map[string]any{"title": "t", "project": "", "files": []map[string]any{{"path": "a.html", "content": "x"}}}); !isErr || text != errBotFull.Error() {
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

// A small body (JSON, an MCP call) that stops coming is dropped after bodyWait; once read, the deadline is
// lifted (by net/http, readBy), so a handler that works on (Ask) keeps its request.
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
		if d := time.Since(start); d > 3*time.Second || line == "" {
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
	a.filesNode = a.node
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
	mcp := do(a.Handler(a.MCPHandler()), "POST", "/mcp", `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`, append(lost, "Content-Type", "application/json", "Accept", "application/json, text/event-stream")...)
	if mcp.Code != http.StatusServiceUnavailable {
		t.Errorf("mcp: %d", mcp.Code)
	}
	if _, err := a.store.Publish(&Meta{Title: "t", Bot: true}, func(put func(string, io.Reader) error) error {
		return put("a.html", strings.NewReader("x"))
	}); err != errWhoIs {
		t.Errorf("the store took a bot's publish with no creator: %v", err)
	}
	if rec := do(app, "GET", "/api/artifacts", "", bot1...); rec.Code != http.StatusOK {
		t.Errorf("a bot: %d", rec.Code)
	}
}

// A file kept into later versions (keep_files) counts once toward a bot's quota, as it takes the disk once;
// on a disk without hard links it is copied, and counts each time.
func TestKeptFilesCountOnce(t *testing.T) {
	for _, links := range []bool{true, false} {
		if !links {
			defer func(f func(string, string) error) { hardLink = f }(hardLink)
			hardLink = func(string, string) error { return syscall.ENOTSUP }
		}
		s, err := NewStore(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		pub := func(id string, files map[string]string) *Meta {
			m, err := s.Publish(&Meta{ID: id, Title: "t", Bot: true, Creator: "n-bot1", KeepFiles: id != ""}, func(put func(string, io.Reader) error) error {
				for name, body := range files {
					if err := put(name, strings.NewReader(body)); err != nil {
						return err
					}
				}
				return nil
			})
			if err != nil {
				t.Fatal(err)
			}
			return m
		}
		big := strings.Repeat("v", 10000)
		m := pub("", map[string]string{"video.mp4": big, "index.html": "1"})
		for range 3 {
			m = pub(m.ID, map[string]string{"index.html": "2"})
		}
		got, want := s.usedBy("n-bot1"), int64(10000)
		if !links {
			want = 40000
		}
		if got < want || got > want+2000 { // and meta.json
			t.Errorf("hard links %v: %d bytes counted, want about %d", links, got, want)
		}
		if f, err := s.Open(m.ID, 4, "video.mp4"); err != nil {
			t.Errorf("hard links %v: the kept file: %v", links, err)
		} else {
			f.Close()
		}
	}
}
