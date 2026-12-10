package server

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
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
		n := a.sent.waiting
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

// The owner's stop: the agents waiting are told to stop, and so is one calling again a moment after; then waiting
// works again. Another member can't see or stop them.
func TestStopWaiting(t *testing.T) {
	a, app, _ := newTestApp(t)
	a.Owner = func(r *http.Request) (bool, error) { return r.Header.Get("X-Member") == "", nil }
	defer func(m, g time.Duration) { waitMax, waitGap = m, g }(waitMax, waitGap)
	waitMax, waitGap = 3*time.Second, 500*time.Millisecond
	owner := mcpClient(t, a)
	wait := func() WaitOut {
		t.Helper()
		text, isErr := call(t, owner, "wait_for_comments", map[string]any{})
		var out WaitOut
		if isErr || json.Unmarshal([]byte(text), &out) != nil {
			t.Fatalf("wait_for_comments: %s", text)
		}
		return out
	}
	waiting := func(hdr ...string) (int, bool) {
		rec := do(app, "GET", "/api/agents/waiting", "", hdr...)
		var out struct{ Waiting bool }
		json.Unmarshal(rec.Body.Bytes(), &out)
		return rec.Code, out.Waiting
	}
	stop := func(hdr ...string) int {
		return do(app, "POST", "/api/agents/stop", "{}", append(append([]string{}, page...), hdr...)...).Code
	}

	if c, w := waiting(); c != 200 || w {
		t.Errorf("none waits: %d %v", c, w)
	}
	got := make(chan WaitOut)
	go func() { got <- wait() }()
	for deadline := time.Now().Add(3 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		if _, w := waiting(); w {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("not waiting")
		}
	}
	if c, _ := waiting("X-Member", "1"); c != 403 {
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
	if out := wait(); !out.Stop { // calling again at once
		t.Errorf("called again: %+v", out)
	}
	if _, w := waiting(); w {
		t.Error("stopped, said waiting")
	}
	time.Sleep(waitGap)
	waitMax = 200 * time.Millisecond
	if out := wait(); out.Stop { // asked to wait again later
		t.Errorf("later: %+v", out)
	}
}
