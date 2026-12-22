package server

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"testing"
	"time"

	"artitail/internal/store"
)

func TestDeliveryStatus(t *testing.T) {
	a, h, _ := newTestApp(t)
	a.Owner = func(r *http.Request) (bool, error) { return r.Header.Get("X-Member") == "", nil }
	m := publish(t, h, "", map[string]string{"a.html": "x"})
	path := "/api/artifacts/" + m.ID
	status := func() *delivery {
		t.Helper()
		r := do(h, "GET", path+"/delivery", "")
		var out struct{ Delivery *delivery }
		if r.Code != 200 || json.Unmarshal(r.Body.Bytes(), &out) != nil {
			t.Fatalf("status: %d %s", r.Code, r.Body)
		}
		return out.Delivery
	}
	if status() != nil {
		t.Fatal("unsent has a status")
	}
	m, _ = a.Store.AddComment(m.ID, "", 1, store.Spot{}, "first", "me")
	first := m.Comments[0].ID
	do(h, "POST", path+"/send", "{}", page...)
	if d := status(); d == nil || d.State != "queued" || !slices.Equal(d.Comments, []string{first}) {
		t.Fatalf("queued: %+v", d)
	}
	// Added after sending: never labelled as part of the earlier send.
	m, _ = a.Store.AddComment(m.ID, "", 1, store.Spot{}, "later", "me")
	ids, _ := a.sent.take(context.Background(), time.Second, false, "", func(string) bool { return true })
	if !slices.Equal(ids, []string{m.ID}) {
		t.Fatal(ids)
	}
	if d := status(); d == nil || d.State != "dispatched" || d.Dispatched == nil || d.Sent.After(*d.Dispatched) || !slices.Equal(d.Comments, []string{first}) {
		t.Fatalf("dispatched: %+v", d)
	}
	// An unrelated new version isn't evidence of addressing the request.
	publish(t, h, m.ID, map[string]string{"a.html": "y"})
	if status() == nil {
		t.Fatal("unrelated version cleared the send")
	}
	a.Store.SetCommentDone(m.ID, first, true)
	if status() != nil {
		t.Fatal("new comment inherited old send")
	}
	do(h, "POST", path+"/send", "{}", page...)
	if d := status(); d == nil || d.State != "queued" || !slices.Equal(d.Comments, []string{m.Comments[1].ID}) {
		t.Fatalf("resend: %+v", d)
	}
	if r := do(h, "GET", path+"/delivery", "", "X-Member", "1"); r.Code != 403 {
		t.Fatalf("member: %d", r.Code)
	}
	a.Node = func(*http.Request) (string, bool) { return "bot", true }
	if r := do(h, "GET", path+"/delivery", ""); r.Code != 403 {
		t.Fatalf("bot: %d", r.Code)
	}
	a.Node = nil
	a.Store.DeleteComment(m.ID, m.Comments[1].ID)
	if status() != nil {
		t.Fatal("deleted comment remains sent")
	}
	// Restart has no delivery history (comments themselves are on disk).
	var restarted sent
	if restarted.delivery(m) != nil {
		t.Fatal("restart invented delivery")
	}
}

func TestDeliveryResendDuringTake(t *testing.T) {
	var s sent
	s.add("a", "", "old")
	calls := 0
	ids, _ := s.take(context.Background(), time.Second, false, "", func(string) bool {
		calls++
		if calls == 1 {
			s.add("a", "", "new")
		}
		return true
	})
	if calls != 2 || !slices.Equal(ids, []string{"a"}) {
		t.Fatalf("new send lost: %d %v", calls, ids)
	}
	m := &store.Meta{ID: "a", Comments: []store.Comment{{ID: "old"}, {ID: "new"}}}
	d := s.delivery(m)
	if d == nil || d.State != "dispatched" || !slices.Equal(d.Comments, []string{"new"}) {
		t.Fatalf("stale send won: %+v", d)
	}
	// The caller cannot change the stored snapshot.
	d.Comments[0] = "changed"
	if s.delivery(m).Comments[0] != "new" {
		t.Fatal("status aliases stored comments")
	}
}

func TestDeliveryCancelledOrStoppedDuringTake(t *testing.T) {
	for _, stop := range []bool{false, true} {
		var s sent
		s.add("a", "", "c")
		ctx, cancel := context.WithCancel(context.Background())
		ids, stopped := s.take(ctx, time.Second, false, "", func(string) bool {
			if stop {
				s.stop()
			} else {
				cancel()
			}
			return true
		})
		cancel()
		m := &store.Meta{ID: "a", Comments: []store.Comment{{ID: "c"}}}
		if len(ids) != 0 || stopped != stop || s.delivery(m).State != "queued" {
			t.Fatalf("cancel/stop dispatched: %v %v", ids, stopped)
		}
		ids, _ = s.take(context.Background(), time.Second, true, "", func(string) bool { return true })
		if !slices.Equal(ids, []string{"a"}) {
			t.Fatal("lost cancelled send", ids)
		}
	}
}

func TestDeliveryDiscardAndExpiry(t *testing.T) {
	var s sent
	s.add("a", "", "c")
	s.take(context.Background(), time.Millisecond, false, "", func(string) bool { return false })
	if len(s.deliveries) != 0 {
		t.Fatal("invalid send kept")
	}
	s.add("a", "", "c")
	s.take(context.Background(), time.Second, false, "", func(string) bool { return true })
	old := time.Now().Add(-25 * time.Hour)
	s.deliveries["a"].Dispatched = &old
	if s.delivery(&store.Meta{ID: "a", Comments: []store.Comment{{ID: "c"}}}) != nil {
		t.Fatal("expired send kept")
	}
}

// Validate the whole batch before dispatching any of it: cancellation or stop while reading a later
// artifact must leave every still-current send queued, including those already validated.
func TestDeliveryBatchInterrupted(t *testing.T) {
	for _, stop := range []bool{false, true} {
		var s sent
		s.add("a", "", "first")
		s.add("b", "", "second")
		ctx, cancel := context.WithCancel(context.Background())
		ids, stopped := s.take(ctx, time.Second, false, "", func(id string) bool {
			if id == "b" {
				if stop {
					s.stop()
				} else {
					cancel()
				}
			}
			return true
		})
		cancel()
		if len(ids) != 0 || stopped != stop {
			t.Errorf("partial dispatch: %v stop=%v (want %v)", ids, stopped, stop)
		}
		for _, id := range []string{"a", "b"} {
			if s.deliveries[id].State != "queued" {
				t.Errorf("%s was dispatched", id)
			}
		}
		ids, _ = s.take(context.Background(), time.Second, true, "", func(string) bool { return true })
		if !slices.Equal(ids, []string{"a", "b"}) {
			t.Errorf("lost batch: %v", ids)
		}
	}
}
