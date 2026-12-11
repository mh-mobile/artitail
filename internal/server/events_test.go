package server

import (
	"bufio"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// The owner's page or app hears at once, and again on each version published (by anyone); others are refused;
// past eventsMax streams one is refused; a stream ends after eventsFor.
func TestEvents(t *testing.T) {
	defer func(p, f time.Duration) { eventsPing, eventsFor = p, f }(eventsPing, eventsFor)
	eventsPing, eventsFor = 50*time.Millisecond, time.Second
	a, app, _ := newTestApp(t)
	a.Store.Published = a.Published
	owner := true
	a.Owner = func(*http.Request) (bool, error) { return owner, nil }
	srv := httptest.NewServer(app)
	defer srv.Close()
	open := func() (*http.Response, context.CancelFunc) {
		t.Helper()
		ctx, cancel := context.WithCancel(context.Background())
		r, _ := http.NewRequestWithContext(ctx, "GET", srv.URL+"/api/events", nil)
		r.Host = "example.com" // AppURL's
		r.Header.Set("Sec-Fetch-Site", "same-origin")
		res, err := http.DefaultClient.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		return res, cancel
	}
	res, cancel := open()
	defer cancel()
	if res.StatusCode != 200 || res.Header.Get("Content-Type") != "text/event-stream" {
		t.Fatalf("%d %s", res.StatusCode, res.Header)
	}
	lines := make(chan string)
	go func() {
		sc := bufio.NewScanner(res.Body)
		for sc.Scan() {
			lines <- sc.Text()
		}
		close(lines)
	}()
	next := func() string { // the next data line, past pings
		t.Helper()
		for {
			select {
			case l, ok := <-lines:
				if !ok {
					return "(ended)"
				}
				if strings.HasPrefix(l, "data:") {
					return l
				}
			case <-time.After(2 * time.Second):
				return "(nothing)"
			}
		}
	}
	if l := next(); l != "data: published" {
		t.Errorf("on connect: %s", l)
	}
	publish(t, app, "", map[string]string{"a.html": "x"})
	if l := next(); l != "data: published" {
		t.Errorf("on publish: %s", l)
	}
	if l := next(); l != "(ended)" {
		t.Errorf("after eventsFor: %s", l)
	}
	owner = false
	if res, cancel := open(); res.StatusCode != http.StatusForbidden {
		t.Errorf("not the owner: %d", res.StatusCode)
		cancel()
	}
	owner = true
	a.events.mu.Lock()
	for range eventsMax {
		a.events.subs[make(chan struct{}, 1)] = true
	}
	a.events.mu.Unlock()
	if res, cancel := open(); res.StatusCode != http.StatusServiceUnavailable {
		t.Errorf("past eventsMax: %d", res.StatusCode)
		cancel()
	}
}
