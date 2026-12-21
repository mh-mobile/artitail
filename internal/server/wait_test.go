package server

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// The owner sends an artifact's open comments to their agent waiting in wait_for_comments: it gets the id, only
// one agent gets it, one sent before an agent waits is kept for it, and another member's agent waits for nothing.
func TestWaitForComments(t *testing.T) {
	a, app, _ := newTestApp(t)
	a.Owner = func(r *http.Request) (bool, error) { return r.Header.Get("X-Member") == "", nil }
	defer func(m, g time.Duration) { waitMax, waitGap = m, g }(waitMax, waitGap)
	waitMax, waitGap = 300*time.Millisecond, time.Hour
	m := publish(t, app, "", map[string]string{"a.html": "x"})
	send := func(hdr ...string) (int, bool) {
		rec := do(app, "POST", "/api/artifacts/"+m.ID+"/send", "{}", append(append([]string{}, page...), hdr...)...)
		var out struct{ Waiting bool }
		json.Unmarshal(rec.Body.Bytes(), &out)
		return rec.Code, out.Waiting
	}
	owner := mcpClient(t, a) // app keeps its host: made before
	wait := func() []string {
		t.Helper()
		text, isErr := call(t, owner, "wait_for_comments", map[string]any{})
		var out WaitOut
		if isErr || json.Unmarshal([]byte(text), &out) != nil {
			t.Fatalf("wait_for_comments: %s", text)
		}
		return out.IDs
	}

	if c, _ := send(); c != 409 {
		t.Errorf("sent with no open comments: %d", c)
	}
	do(app, "POST", "/api/artifacts/"+m.ID+"/comments", `{"version":1,"text":"bigger"}`, page...)
	if c, _ := send("X-Member", "1"); c != 403 {
		t.Errorf("another member sent: %d", c)
	}
	if text, isErr := call(t, mcpClient(t, a, "X-Member", "1"), "wait_for_comments", map[string]any{}); !isErr || !strings.Contains(text, "owner") {
		t.Errorf("another member's agent waited: %s", text)
	}
	if ids := wait(); len(ids) != 0 { // nothing sent: empty at the end of the wait
		t.Errorf("nothing sent, got %v", ids)
	}

	// sent before anyone waits: kept for the next; and said waiting, as one waited a moment ago (waitGap)
	if c, w := send(); c != 200 || !w {
		t.Errorf("send: %d, waiting %v", c, w)
	}
	send() // twice: once in the queue
	if ids := wait(); !slices.Equal(ids, []string{m.ID}) {
		t.Errorf("queued: %v", ids)
	}
	if ids := wait(); len(ids) != 0 {
		t.Errorf("given twice: %v", ids)
	}

	// two waiting, one send: one of them gets it; said waiting, though none ended a moment ago
	waitMax, waitGap = 1500*time.Millisecond, 0
	var mu sync.Mutex
	var got [][]string
	var wg sync.WaitGroup
	for range 2 {
		wg.Go(func() { ids := wait(); mu.Lock(); got = append(got, ids); mu.Unlock() })
	}
	for deadline := time.Now().Add(3 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		a.sent.mu.Lock()
		n := a.sent.waiting[""]
		a.sent.mu.Unlock()
		if n == 2 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("%d waiting", n)
		}
	}
	if _, w := send(); !w {
		t.Error("two waiting, said none")
	}
	wg.Wait()
	if n := len(got[0]) + len(got[1]); n != 1 {
		t.Errorf("two waiting got %v", got)
	}

	// addressed meanwhile: not given
	waitMax = 300 * time.Millisecond
	send()
	do(app, "PATCH", "/api/artifacts/"+m.ID+"/comments/"+comments(t, a, m.ID)[0].ID, `{"done":true}`, page...)
	if ids := wait(); len(ids) != 0 {
		t.Errorf("addressed comments given: %v", ids)
	}
	do(app, "PATCH", "/api/artifacts/"+m.ID+"/comments/"+comments(t, a, m.ID)[0].ID, `{"done":false}`, page...)
	if c, w := send(); c != 200 || w { // none waits now, and waitGap 0
		t.Error("no one waiting, said waiting")
	}
}

// The owner's stop: the agents waiting are told to stop, and so is one calling again later (done addressing
// comments), until a new wait starts (the user asked again) or stopFor passes. Another member can't see or stop them.
func TestStopWaiting(t *testing.T) {
	a, app, _ := newTestApp(t)
	a.Owner = func(r *http.Request) (bool, error) { return r.Header.Get("X-Member") == "", nil }
	defer func(m, g, f time.Duration) { waitMax, waitGap, stopFor = m, g, f }(waitMax, waitGap, stopFor)
	waitMax, waitGap = 3*time.Second, 200*time.Millisecond
	owner := mcpClient(t, a)
	wait := func(args map[string]any) WaitOut {
		t.Helper()
		text, isErr := call(t, owner, "wait_for_comments", args)
		var out WaitOut
		if isErr || json.Unmarshal([]byte(text), &out) != nil {
			t.Fatalf("wait_for_comments: %s", text)
		}
		return out
	}
	var recent bool
	status := func(hdr ...string) (code int, waiting, stopped bool) {
		rec := do(app, "GET", "/api/agents/waiting", "", hdr...)
		var out struct{ Waiting, Recent, Stopped bool }
		json.Unmarshal(rec.Body.Bytes(), &out)
		recent = out.Recent
		return rec.Code, out.Waiting, out.Stopped
	}
	stop := func(hdr ...string) int {
		return do(app, "POST", "/api/agents/stop", "{}", append(append([]string{}, page...), hdr...)...).Code
	}

	if c, w, st := status(); c != 200 || w || st || recent {
		t.Errorf("none waits: %d %v %v %v", c, w, st, recent)
	}
	got := make(chan WaitOut)
	waitMax = 200 * time.Millisecond
	wait(map[string]any{"start": true})
	time.Sleep(2 * waitGap)
	if _, w, _ := status(); w || !recent { // ended a while ago: addressing comments, maybe
		t.Errorf("a while after: waiting %v, recent %v", w, recent)
	}
	waitMax = 3 * time.Second
	go func() { got <- wait(nil) }()
	for deadline := time.Now().Add(3 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		if _, w, _ := status(); w {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("not waiting")
		}
	}
	if c, _, _ := status("X-Member", "1"); c != 403 {
		t.Errorf("another member asked: %d", c)
	}
	if c := stop("X-Member", "1"); c != 403 {
		t.Errorf("another member stopped: %d", c)
	}
	start := time.Now()
	if c := stop(); c != 204 {
		t.Errorf("stop: %d", c)
	}
	if out := <-got; !out.Stop || time.Since(start) > time.Second {
		t.Errorf("the one waiting: %+v after %v", out, time.Since(start))
	}
	time.Sleep(2 * waitGap) // an agent done addressing comments, calling again
	if out := wait(nil); !out.Stop {
		t.Errorf("called again later: %+v", out)
	}
	if _, w, st := status(); w || !st || recent {
		t.Errorf("stopped: waiting %v, stopped %v, recent %v", w, st, recent)
	}
	waitMax = 200 * time.Millisecond
	if out := wait(map[string]any{"start": true}); out.Stop { // the user asked it to wait again
		t.Errorf("a new wait: %+v", out)
	}
	if _, _, st := status(); st {
		t.Error("a new wait left the stop")
	}
	stop()
	stopFor = 100 * time.Millisecond
	time.Sleep(stopFor)
	if out := wait(nil); out.Stop {
		t.Errorf("after stopFor: %+v", out)
	}
}

// An agent interrupted while it waits: its call ends then, and what is sent after is kept for the next one
func TestWaitEndsWithTheAgent(t *testing.T) {
	a, app, _ := newTestApp(t)
	a.Owner = theOwner
	defer func(m, g time.Duration) { waitMax, waitGap = m, g }(waitMax, waitGap)
	waitMax, waitGap = 5*time.Second, 0
	m := publish(t, app, "", map[string]string{"a.html": "x"})
	do(app, "POST", "/api/artifacts/"+m.ID+"/comments", `{"version":1,"text":"bigger"}`, page...)
	owner := mcpClient(t, a)
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	owner.CallTool(ctx, &mcp.CallToolParams{Name: "wait_for_comments", Arguments: map[string]any{}})
	for deadline := time.Now().Add(2 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		if w, _, _ := a.sent.status(); !w {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("still waiting after the agent went")
		}
	}
	do(app, "POST", "/api/artifacts/"+m.ID+"/send", "{}", page...)
	waitMax = 300 * time.Millisecond
	if text, _ := call(t, owner, "wait_for_comments", map[string]any{}); !strings.Contains(text, m.ID) {
		t.Errorf("the next one: %s", text)
	}
}

// An agent interrupted whose client says so and leaves the call open (the MCP TypeScript SDK): its wait ends too, what
// is sent after is the next one's, and another device's word ends no one's wait.
func TestWaitCancelledByNotification(t *testing.T) {
	a, app, _ := newTestApp(t)
	a.Owner = theOwner
	a.Node = func(r *http.Request) (string, bool) { return cmp.Or(r.Header.Get("X-Node"), "mac"), false }
	defer func(m, g time.Duration) { waitMax, waitGap = m, g }(waitMax, waitGap)
	waitMax, waitGap = 5*time.Second, 0
	m := publish(t, app, "", map[string]string{"a.html": "x"})
	do(app, "POST", "/api/artifacts/"+m.ID+"/comments", `{"version":1,"text":"bigger"}`, page...)
	owner := mcpClient(t, a)
	post := func(body, node string) *http.Response {
		req, _ := http.NewRequest("POST", a.AppURL+"/mcp", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		req.Header.Set("X-Node", node)
		r, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Error(err)
			return nil
		}
		r.Body.Close()
		return r
	}
	waiting := func(want bool) bool {
		for deadline := time.Now().Add(time.Second); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
			if w, _, _ := a.sent.status(); w == want {
				return true
			}
		}
		return false
	}
	ended := make(chan struct{})
	go func() {
		post(`{"jsonrpc":"2.0","id":7,"method":"tools/call","params":{"name":"wait_for_comments","arguments":{}}}`, "mac")
		close(ended)
	}()
	if !waiting(true) {
		t.Fatal("it doesn't wait")
	}
	gone := `{"jsonrpc":"2.0","method":"notifications/cancelled","params":{"requestId":%s}}`
	post(fmt.Sprintf(gone, "7"), "other")
	post(fmt.Sprintf(gone, "8"), "mac")
	if waiting(false) {
		t.Error("ended by another device's, or for another call")
	}
	if r := post(fmt.Sprintf(gone, "7"), "mac"); r.StatusCode != 202 || !waiting(false) {
		t.Fatalf("cancelled (%d), and still waiting", r.StatusCode)
	}
	<-ended
	do(app, "POST", "/api/artifacts/"+m.ID+"/send", "{}", page...)
	waitMax = 300 * time.Millisecond
	if text, _ := call(t, owner, "wait_for_comments", map[string]any{}); !strings.Contains(text, m.ID) {
		t.Errorf("the next one: %s", text)
	}
}

// A call whose agent is gone takes nothing: it stays for the next
func TestGoneTakesNothing(t *testing.T) {
	var s sent
	s.add("a", "")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if ids, _ := s.take(ctx, time.Second, false, "", func(string) bool { return true }); len(ids) != 0 {
		t.Errorf("gone, took %v", ids)
	}
	if w, r, _ := s.status(); w || r {
		t.Errorf("gone, still waiting %v, recent %v", w, r)
	}
	if ids, _ := s.take(context.Background(), time.Second, false, "", func(string) bool { return true }); !slices.Equal(ids, []string{"a"}) {
		t.Errorf("the next: %v", ids)
	}
}

// Each to the agent of its project: one waiting for another project doesn't take it, nor say it waits; one waiting for
// any project does. Over MCP, project is the call's
func TestWaitByProject(t *testing.T) {
	defer func(g time.Duration) { waitGap = g }(waitGap)
	waitGap = 0
	all := func(string) bool { return true }
	var s sent
	if s.add("b1", "Repo-B") {
		t.Error("none waiting, said one")
	}
	if ids, _ := s.take(context.Background(), 10*time.Millisecond, false, "repo-a", all); len(ids) != 0 {
		t.Errorf("repo-a took %v", ids)
	}
	got := make(chan []string)
	go func() { ids, _ := s.take(context.Background(), 2*time.Second, false, "repo-a", all); got <- ids }()
	for deadline := time.Now().Add(2 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		s.mu.Lock()
		n := s.waiting["repo-a"]
		s.mu.Unlock()
		if n == 1 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("repo-a not waiting")
		}
	}
	if s.add("b2", "repo-b") {
		t.Error("only repo-a waits, said one waits for repo-b's")
	}
	if !s.add("a1", "repo-a") {
		t.Error("repo-a waits, said none")
	}
	if ids := <-got; !slices.Equal(ids, []string{"a1"}) {
		t.Errorf("repo-a got %v", ids)
	}
	if ids, _ := s.take(context.Background(), time.Second, false, "REPO-B", all); !slices.Equal(ids, []string{"b1", "b2"}) {
		t.Errorf("repo-b got %v", ids)
	}
	if ids, _ := s.take(context.Background(), time.Second, false, "", all); len(ids) != 0 {
		t.Errorf("any got %v", ids)
	}
	// one of no project: to an agent of any
	s.add("none", "")
	if ids, _ := s.take(context.Background(), time.Second, false, "repo-a", all); !slices.Equal(ids, []string{"none"}) {
		t.Errorf("none's: %v", ids)
	}
	// sent again after a move: to the project it's in now; the name as the store keeps it (spaces trimmed)
	s.add("moved", "repo-old")
	s.add("moved", "repo-new")
	if ids, _ := s.take(context.Background(), 10*time.Millisecond, false, "repo-old", all); len(ids) != 0 {
		t.Errorf("the old project's took %v", ids)
	}
	if ids, _ := s.take(context.Background(), time.Second, false, " Repo-New\n", all); !slices.Equal(ids, []string{"moved"}) {
		t.Errorf("the new project's: %v", ids)
	}
	// while its project's agent waits, one waiting for any doesn't take it; once that one's gone, it does
	s.mu.Lock()
	s.waiting["repo-e"] = 1
	s.mu.Unlock()
	s.add("e1", "repo-e")
	if ids, _ := s.take(context.Background(), 10*time.Millisecond, false, "", all); len(ids) != 0 {
		t.Errorf("any took its project's: %v", ids)
	}
	s.mu.Lock()
	delete(s.waiting, "repo-e")
	s.mu.Unlock()
	if ids, _ := s.take(context.Background(), time.Second, false, "", all); !slices.Equal(ids, []string{"e1"}) {
		t.Errorf("its project's gone, any: %v", ids)
	}

	a, app, _ := newTestApp(t)
	a.Owner = theOwner
	defer func(m time.Duration) { waitMax = m }(waitMax)
	waitMax = 300 * time.Millisecond
	body, ct := multipartBody(t, map[string]string{"project": "repo-c"}, map[string]string{"a.html": "x"})
	m := publishOK(t, app, body, ct)
	do(app, "POST", "/api/artifacts/"+m.ID+"/comments", `{"version":1,"text":"bigger"}`, page...)
	do(app, "POST", "/api/artifacts/"+m.ID+"/send", "{}", page...)
	owner := mcpClient(t, a)
	if text, _ := call(t, owner, "wait_for_comments", map[string]any{"project": "repo-d"}); strings.Contains(text, m.ID) {
		t.Errorf("another project's: %s", text)
	}
	if text, _ := call(t, owner, "wait_for_comments", map[string]any{"project": "repo-c"}); !strings.Contains(text, m.ID) {
		t.Errorf("its project's: %s", text)
	}
}
