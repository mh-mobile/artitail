package server

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"
)

// The owner's sends as the MCP event comments.sent, by poll: the first poll of a subscription takes nothing, a
// later one takes what is queued (sent before the subscription too), as wait_for_comments does: given once, shown
// dispatched. Only the owner's agents poll; the owner's stop ends a subscription, and a new one lifts it.
func TestMCPEvents(t *testing.T) {
	a, app, _ := newTestApp(t)
	a.Owner = func(r *http.Request) (bool, error) { return r.Header.Get("X-Member") == "", nil }
	defer func(m, g time.Duration) { waitMax, waitGap = m, g }(waitMax, waitGap)
	waitMax, waitGap = 100*time.Millisecond, time.Hour
	srv := httptest.NewServer(nil)
	defer srv.Close()
	a.AppURL = srv.URL
	srv.Config.Handler = a.Handler(a.MCPHandler())

	// rpc sends one request on protocol 2026-07-28, as Claude Code does, and returns its result or error
	rpc := func(method, name, params string, hdr ...string) (res map[string]any, code float64) {
		t.Helper()
		meta := `"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28","io.modelcontextprotocol/clientCapabilities":{"extensions":{"io.modelcontextprotocol/events":{}}},"io.modelcontextprotocol/clientInfo":{"name":"t","version":"0"}}`
		req := fmt.Sprintf(`{"jsonrpc":"2.0","id":1,"method":%q,"params":{%s%s}}`, method, meta, params)
		r, _ := http.NewRequest("POST", srv.URL+"/mcp", strings.NewReader(req))
		for k, v := range map[string]string{"Content-Type": "application/json", "Accept": "application/json, text/event-stream", "Mcp-Protocol-Version": "2026-07-28", "Mcp-Method": method} {
			r.Header.Set(k, v)
		}
		if name != "" {
			r.Header.Set("Mcp-Name", name)
		}
		for i := 0; i+1 < len(hdr); i += 2 {
			r.Header.Set(hdr[i], hdr[i+1])
		}
		resp, err := http.DefaultClient.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var raw []byte
		body, _ := io.ReadAll(resp.Body)
		for line := range strings.SplitSeq(string(body), "\n") { // an SSE answer, or plain JSON
			if s, ok := strings.CutPrefix(line, "data: "); ok {
				raw = []byte(s)
			} else if strings.HasPrefix(line, "{") {
				raw = []byte(line)
			}
		}
		var out struct {
			Result map[string]any
			Error  struct{ Code float64 }
		}
		if err := json.Unmarshal(raw, &out); err != nil {
			t.Fatalf("%s: %d %q", method, resp.StatusCode, body)
		}
		return out.Result, out.Error.Code
	}
	poll := func(cursor string, extra ...string) (events []any, res map[string]any, code float64) {
		t.Helper()
		c := "null"
		if cursor != "" {
			c = fmt.Sprintf("%q", cursor)
		}
		res, code = rpc("events/poll", "comments.sent", `,"name":"comments.sent","cursor":`+c+strings.Join(extra, ""))
		if res != nil {
			events, _ = res["events"].([]any)
			if res["resultType"] != "complete" || res["events"] == nil {
				t.Errorf("poll result: %v", res)
			}
		}
		return events, res, code
	}
	state := func(id string) string {
		var out struct{ Delivery *delivery }
		json.Unmarshal(do(app, "GET", "/api/artifacts/"+id+"/delivery", "").Body.Bytes(), &out)
		if out.Delivery == nil {
			return ""
		}
		return out.Delivery.State
	}

	// discovery
	if res, _ := rpc("server/discover", "", ""); !strings.Contains(fmt.Sprint(res["capabilities"]), "io.modelcontextprotocol/events") || !strings.Contains(fmt.Sprint(res["capabilities"]), "tools") {
		t.Errorf("discover: %v", res)
	}
	if res, _ := rpc("events/list", "", ""); res["resultType"] != "complete" || !strings.Contains(fmt.Sprint(res["events"]), "comments.sent") || !strings.Contains(fmt.Sprint(res["events"]), "delivery:[poll]") {
		t.Errorf("events/list: %v", res)
	}

	// refused
	if _, _, code := poll("queue", ""); code != 0 {
		t.Errorf("owner's poll refused: %v", code)
	}
	if _, code := rpc("events/poll", "comments.sent", `,"name":"comments.sent","cursor":"queue"`, "X-Member", "1"); code != -32024 {
		t.Errorf("another member polled: %v", code)
	}
	if _, code := rpc("events/poll", "other", `,"name":"comments.sent","cursor":"queue"`); code != -32020 {
		t.Errorf("Mcp-Name not params.name: %v", code)
	}
	if _, code := rpc("events/poll", "", `,"name":"comments.sent","cursor":"queue"`); code != 0 {
		t.Errorf("no Mcp-Name: %v", code) // which clients send it is unknown: only a wrong one is refused
	}
	if _, code := rpc("events/poll", "other", `,"name":"other","cursor":"queue"`); code != -32023 {
		t.Errorf("unknown event: %v", code)
	}

	// sent before the subscription: its first poll takes nothing, the next takes it
	m := publish(t, app, "", map[string]string{"a.html": "x"})
	do(app, "POST", "/api/artifacts/"+m.ID+"/comments", `{"version":1,"text":"bigger"}`, page...)
	do(app, "POST", "/api/artifacts/"+m.ID+"/send", "{}", page...)
	if ev, res, _ := poll(""); len(ev) != 0 || res["cursor"] != "queue" || state(m.ID) != "queued" {
		t.Errorf("first poll: %v, %s", res, state(m.ID))
	}
	ev, res, _ := poll("queue")
	if len(ev) != 1 || state(m.ID) != "dispatched" || res["nextPollMs"] == nil {
		t.Fatalf("second poll: %v, %s", res, state(m.ID))
	}
	e := ev[0].(map[string]any)
	if d := e["data"].(map[string]any); d["id"] != m.ID || e["name"] != "comments.sent" || !strings.HasPrefix(e["eventId"].(string), m.ID+"-") || e["timestamp"] == "" {
		t.Errorf("event: %v", e)
	}
	if ev, _, _ := poll("queue"); len(ev) != 0 {
		t.Errorf("given twice: %v", ev)
	}
	if ids, _ := a.sent.take(t.Context(), waitMax, false, "", func(string) bool { return true }); len(ids) != 0 {
		t.Errorf("a poll took it, and wait_for_comments too: %v", ids)
	}

	// another project's send: not taken, it stays queued; maxEvents: the rest stay, hasMore
	a.sent.add("x", "repo-a", "c1")
	if ev, _, _ := poll("queue", `,"arguments":{"project":"repo-b"}`); len(ev) != 0 || len(a.sent.queue) != 1 {
		t.Errorf("another project's: %v, queue %v", ev, a.sent.queue)
	}
	a.sent.queue = nil
	m2 := publish(t, app, "", map[string]string{"a.html": "y"})
	do(app, "POST", "/api/artifacts/"+m2.ID+"/comments", `{"version":1,"text":"red"}`, page...)
	do(app, "POST", "/api/artifacts/"+m.ID+"/send", "{}", page...)
	do(app, "POST", "/api/artifacts/"+m2.ID+"/send", "{}", page...)
	ev, res, _ = poll("queue", `,"maxEvents":1`)
	if len(ev) != 1 || res["hasMore"] != true {
		t.Errorf("maxEvents 1: %v", res)
	}
	ev2, _, _ := poll("queue", `,"maxEvents":-1`) // no limit, not none
	if len(ev2) != 1 {
		t.Fatalf("the rest: %v", ev2)
	}
	got := []string{ev[0].(map[string]any)["data"].(map[string]any)["id"].(string), ev2[0].(map[string]any)["data"].(map[string]any)["id"].(string)}
	if !slices.Equal(got, []string{m.ID, m2.ID}) {
		t.Errorf("in order: %v", got)
	}

	// the owner's stop ends a subscription; a new one lifts it
	do(app, "POST", "/api/agents/stop", "{}", page...)
	do(app, "POST", "/api/artifacts/"+m.ID+"/send", "{}", page...)
	if _, _, code := poll("queue"); code != -32024 || state(m.ID) != "queued" {
		t.Errorf("polled while stopped: %v, %s", code, state(m.ID))
	}
	poll("")
	if ev, _, code := poll("queue"); code != 0 || len(ev) != 1 {
		t.Errorf("after a new subscription: %v, %v", code, ev)
	}

	// a subscriber polling counts as waiting: the app says so
	a.sent.last = map[string]time.Time{}
	poll("")
	if w, _, _ := a.sent.status(); !w {
		t.Error("a subscription, not said waiting")
	}
}

// An open subscription's polls (one every few seconds) are counted in the log once an hour, not a line a minute;
// what a poll has to tell is logged at once.
func TestPollLogHourly(t *testing.T) {
	buf := captureLog(t)
	var p pollLog
	t0 := time.Now()
	for i := range 119 { // every 30 s, for just under an hour
		p.add(t0.Add(time.Duration(i)*30*time.Second), "")
	}
	if buf.String() != "" {
		t.Errorf("logged within the hour:\n%s", buf)
	}
	if p.add(t0.Add(time.Hour), ""); !strings.Contains(buf.String(), "mcp events: 120 polls in 1h0m0s\n") {
		t.Errorf("the hour's count:\n%s", buf)
	}
	buf.Reset()
	if p.add(t0.Add(time.Hour+time.Second), "mcp events: a poll took %d send(s)", 1); !strings.Contains(buf.String(), "a poll took 1 send(s)") {
		t.Errorf("a send given:\n%s", buf)
	}
}
