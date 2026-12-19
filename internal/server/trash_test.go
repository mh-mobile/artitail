package server

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"artitail/internal/store"
)

// Deleted from the page, an artifact is in the owner's trash and comes back from there; its share link, revoked
// by the delete, doesn't. Others see none of it.
func TestTrashRoutes(t *testing.T) {
	a, app, sh := newShareApp(t)
	m := publish(t, app, "", map[string]string{"index.html": "<p>one"})
	o := makeShare(t, app, m.ID, `{"days":7}`)
	list := func() (out []store.Trashed) {
		t.Helper()
		rec := do(app, "GET", "/api/trash", "")
		var j struct{ Trash []store.Trashed }
		if err := json.Unmarshal(rec.Body.Bytes(), &j); err != nil || rec.Code != 200 || j.Trash == nil {
			t.Fatalf("%d %s", rec.Code, rec.Body)
		}
		return j.Trash
	}
	if len(list()) != 0 {
		t.Error("not empty")
	}
	del := func() string {
		t.Helper()
		if rec := do(app, "DELETE", "/api/artifacts/"+m.ID+"?latest=1", ""); rec.Code != 204 {
			t.Fatalf("delete: %d %s", rec.Code, rec.Body)
		}
		return list()[0].Key
	}
	key := del()
	if rec := do(app, "POST", "/api/trash/"+key+"/restore", "{}"); rec.Code != 403 {
		t.Errorf("not from the page: %d", rec.Code)
	}
	if rec := do(app, "POST", "/api/trash/"+key+"/restore", "{}", page...); rec.Code != 204 {
		t.Errorf("put back: %d %s", rec.Code, rec.Body)
	}
	if rec := do(app, "GET", "/api/artifacts/"+m.ID, ""); rec.Code != 200 {
		t.Errorf("back: %d", rec.Code)
	}
	if rec := do(sh, "GET", "/s/"+o.Token+"/", ""); rec.Code != 404 {
		t.Errorf("its share link: %d", rec.Code)
	}
	key = del()
	if rec := do(app, "DELETE", "/api/trash/"+key, "", page...); rec.Code != 204 || len(list()) != 0 {
		t.Errorf("for good: %d %s", rec.Code, rec.Body)
	}
	if rec := do(app, "DELETE", "/api/trash/"+key, "", page...); rec.Code != 404 {
		t.Errorf("twice: %d", rec.Code)
	}
	a.Owner = func(*http.Request) (bool, error) { return false, nil }
	for _, q := range [][2]string{{"GET", "/api/trash"}, {"DELETE", "/api/trash/" + key}, {"POST", "/api/trash/" + key + "/restore"}} {
		if rec := do(app, q[0], q[1], "{}", page...); rec.Code != 403 || strings.Contains(rec.Body.String(), m.ID) {
			t.Errorf("%v, not the owner: %d %s", q, rec.Code, rec.Body)
		}
	}
}

// A key that runs out in under 30 days is said; one with more left, or with expiry turned off, isn't.
func TestExpiresSoon(t *testing.T) {
	now := time.Now()
	for left, want := range map[time.Duration]bool{31 * 24 * time.Hour: false, 29 * 24 * time.Hour: true, time.Hour: true} {
		if at := now.Add(left); (expiresSoon(&at, now) != nil) != want {
			t.Errorf("%v left: %v", left, !want)
		}
	}
	if expiresSoon(nil, now) != nil {
		t.Error("expiry turned off")
	}
}
