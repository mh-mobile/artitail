package server

import (
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"artitail/internal/store"
)

// The owner sets a kind's icon color (kept with the other settings, sent with the list); others can't; a kind or a
// color the page doesn't have is refused; empty puts the default back.
func TestKindColors(t *testing.T) {
	a, app, _ := newTestApp(t)
	a.Settings = &store.SettingsFile{Path: filepath.Join(t.TempDir(), ".settings.json")}
	a.Settings.Update(func(s *store.Settings) { s.Ask = true })
	a.Owner = func(r *http.Request) (bool, error) { return r.Header.Get("X-Owner") != "no", nil }
	set := func(body string, hdr ...string) int {
		return do(app, "POST", "/api/colors", body, append([]string{"Content-Type", "application/json", "Sec-Fetch-Site", "same-origin"}, hdr...)...).Code
	}
	if c := set(`{"kind":"html","color":"#2F6FEB"}`); c != 200 {
		t.Fatalf("%d", c)
	}
	if rec := do(app, "GET", "/api/artifacts", ""); !strings.Contains(rec.Body.String(), `"colors":{"html":"#2f6feb"}`) {
		t.Errorf("list: %s", rec.Body)
	}
	for _, b := range []string{`{"kind":"svg","color":"#000000"}`, `{"kind":"pdf","color":"red"}`, `{"kind":"pdf","color":"#00000"}`} {
		if c := set(b); c != 400 {
			t.Errorf("%s: %d", b, c)
		}
	}
	if c := set(`{"kind":"pdf","color":"#000000"}`, "X-Owner", "no"); c != 403 {
		t.Errorf("not the owner: %d", c)
	}
	set(`{"kind":"html","color":""}`)
	if s := a.Settings.Load(); len(s.Colors) != 0 || !s.Ask {
		t.Errorf("%+v", s)
	}
}
