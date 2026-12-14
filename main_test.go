package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"tailscale.com/client/tailscale/apitype"
	"tailscale.com/ipn/ipnstate"
	"tailscale.com/tailcfg"
	"tailscale.com/types/views"

	"artitail/internal/server"
)

// One data folder, one artitail; and only this user can look into it
func TestLockDir(t *testing.T) {
	dir := t.TempDir()
	os.Chmod(dir, 0o755) // made by an older version
	f, err := lockDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if st, _ := os.Stat(dir); st.Mode().Perm() != 0o700 {
		t.Errorf("data folder: %v", st.Mode())
	}
	if g, err := lockDir(dir); err == nil {
		g.Close()
		t.Fatal("locked twice")
	}
	f.Close()
	if g, err := lockDir(dir); err != nil {
		t.Errorf("not free after close: %v", err)
	} else {
		g.Close()
	}
}
func TestIsOwnerOf(t *testing.T) {
	me := &ipnstate.PeerStatus{UserID: 7}
	who := func(n *tailcfg.Node) *apitype.WhoIsResponse { return &apitype.WhoIsResponse{Node: n} }
	owner := func(n *tailcfg.Node) *apitype.WhoIsResponse {
		return &apitype.WhoIsResponse{Node: n, CapMap: tailcfg.PeerCapMap{server.OwnerCap: nil}}
	}
	tagged := views.SliceOf([]string{"tag:artitail"})
	for name, c := range map[string]struct {
		w    *apitype.WhoIsResponse
		self *ipnstate.PeerStatus
		want bool
	}{
		"my device":                                  {who(&tailcfg.Node{User: 7}), me, true},
		"someone else's":                             {who(&tailcfg.Node{User: 8}), me, false},
		"a tagged device":                            {who(&tailcfg.Node{User: 7, Tags: []string{"tag:ci"}}), me, false},
		"this node tagged":                           {who(&tailcfg.Node{User: 7}), &ipnstate.PeerStatus{UserID: 7, Tags: &tagged}, false},
		"tagged, the policy's owner":                 {owner(&tailcfg.Node{User: 7}), &ipnstate.PeerStatus{Tags: &tagged}, true},
		"tagged, a bot the policy names":             {owner(&tailcfg.Node{User: 7, Tags: []string{"tag:ci"}}), &ipnstate.PeerStatus{Tags: &tagged}, false},
		"untagged: the policy's grant doesn't count": {owner(&tailcfg.Node{User: 8}), me, false},
		"no user on this node":                       {who(&tailcfg.Node{User: 0}), &ipnstate.PeerStatus{}, false},
		"unknown device":                             {&apitype.WhoIsResponse{}, me, false},
		"no answer from WhoIs":                       {nil, me, false},
		"no status of our own":                       {who(&tailcfg.Node{User: 7}), nil, false},
	} {
		if got := isOwnerOf(c.w, c.self); got != c.want {
			t.Errorf("%s: %v", name, got)
		}
	}
}

func TestBotOf(t *testing.T) {
	who := func(n *tailcfg.Node) *apitype.WhoIsResponse { return &apitype.WhoIsResponse{Node: n} }
	for name, c := range map[string]struct {
		w    *apitype.WhoIsResponse
		id   string
		want bool
	}{
		"a tagged device (Grok Bot)": {who(&tailcfg.Node{StableID: "nBOT", Tags: []string{"tag:grokbot"}}), "nBOT", true},
		"a person's device":          {who(&tailcfg.Node{StableID: "nME", User: 7}), "nME", false},
		"unknown device":             {&apitype.WhoIsResponse{}, "", true},
		"no answer from WhoIs":       {nil, "", true},
	} {
		if id, bot := botOf(c.w); id != c.id || bot != c.want {
			t.Errorf("%s: %q %v", name, id, bot)
		}
	}
}

// http://artitail/… (the short name, port 80): to the same path and query at the app's https address, never elsewhere
func TestToApp(t *testing.T) {
	h := toApp("https://artitail.example.ts.net")
	for in, want := range map[string]string{
		"http://artitail/":                "https://artitail.example.ts.net/",
		"http://artitail/abc/2/?q=x":      "https://artitail.example.ts.net/abc/2/?q=x",
		"http://artitail//evil.example/a": "https://artitail.example.ts.net//evil.example/a",
	} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", in, nil))
		if w.Code != http.StatusFound || w.Header().Get("Location") != want {
			t.Errorf("%s: %d %q, want %q", in, w.Code, w.Header().Get("Location"), want)
		}
	}
}
