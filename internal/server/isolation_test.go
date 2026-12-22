package server

import (
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/tailscale/hujson"
)

// The policy the settings show parses (HuJSON, as the admin console takes it) and does what it says: ArtiTail's
// tags in no src, other devices' tags kept, Funnel on the share tag only, the owner's capability, tests.
func TestPolicyFor(t *testing.T) {
	for _, ja := range []bool{true, false} {
		text := PolicyFor("you@example.com", []string{"tag:grokbot"}, ja)
		v, err := hujson.Standardize([]byte("{" + text + "}"))
		if err != nil {
			t.Fatalf("ja=%v: %v\n%s", ja, err, text)
		}
		var p struct {
			TagOwners map[string][]string
			Grants    []struct {
				Src, Dst, IP []string
				App          map[string][]map[string]any
			}
			NodeAttrs []struct{ Target, Attr []string }
			Tests     []struct {
				Src          string
				Accept, Deny []string
			}
		}
		if err := json.Unmarshal(v, &p); err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(p.TagOwners[AppTag], []string{"you@example.com"}) || !slices.Equal(p.TagOwners[ShareTag], []string{"you@example.com"}) {
			t.Errorf("tagOwners: %v", p.TagOwners)
		}
		owner := false
		for _, g := range p.Grants {
			if slices.Contains(g.Src, AppTag) || slices.Contains(g.Src, ShareTag) || slices.Contains(g.Src, "*") {
				t.Errorf("ArtiTail reaches something: %+v", g)
			}
			if _, ok := g.App[OwnerCap]; ok {
				owner = slices.Equal(g.Src, []string{"you@example.com"}) && slices.Equal(g.Dst, []string{AppTag})
			}
		}
		// Only the owner's grant: a rule for everyone would open a tailnet whose policy was narrower
		if !owner || len(p.Grants) != 1 || !strings.Contains(text, `["autogroup:member", "tag:grokbot"]`) {
			t.Errorf("grants: %+v", p.Grants)
		}
		if len(p.NodeAttrs) != 1 || !slices.Equal(p.NodeAttrs[0].Target, []string{ShareTag}) {
			t.Errorf("funnel: %+v", p.NodeAttrs)
		}
		if len(p.Tests) != 3 || p.Tests[0].Src != AppTag || p.Tests[1].Src != ShareTag || len(p.Tests[1].Deny) != 4 ||
			!slices.Contains(p.Tests[1].Deny, "you@example.com:22") || p.Tests[2].Src != "you@example.com" {
			t.Errorf("tests: %+v", p.Tests)
		}
	}
	// A login is quoted as JSON, never spliced in raw
	if _, err := hujson.Standardize([]byte("{" + PolicyFor(`a"b@example.com`, nil, true) + "}")); err != nil {
		t.Error(err)
	}
}

// A node's tags are kept once seen, asked for again at the next start, and missed when they're gone
func TestKeepTags(t *testing.T) {
	dir := t.TempDir()
	if keepTags(dir, nil) || len(SavedTags(dir)) != 0 {
		t.Fatal("never tagged")
	}
	if keepTags(dir, []string{"tag:b", "tag:a"}) || !slices.Equal(SavedTags(dir), []string{"tag:a", "tag:b"}) {
		t.Fatalf("saved: %v", SavedTags(dir))
	}
	if st, _ := os.Stat(tagsFile(dir)); st.Mode().Perm() != 0o600 {
		t.Errorf("mode: %v", st.Mode())
	}
	if !keepTags(dir, nil) || !slices.Equal(SavedTags(dir), []string{"tag:a", "tag:b"}) {
		t.Error("tags gone: not said, or no longer asked for")
	}
	if n := NodeStatus(t.Context(), "artitail-share", "tag:a", dir, nil); !n.Tagged || !n.Off || n.New {
		t.Errorf("off: %+v", n)
	}
	if n := NodeStatus(t.Context(), "artitail-share", ShareTag, dir, nil); n.Tagged { // another tag may be in a src
		t.Errorf("not its tag: %+v", n)
	}
	if n := NodeStatus(t.Context(), "artitail-share", ShareTag, dir+"/none", nil); n.Tagged || !n.New {
		t.Errorf("never joined: %+v", n)
	}
}

// The share node asks for its own tags once it has some; joining first with the app node tagged, for the share
// tag: never as the owner's device
func TestShareTags(t *testing.T) {
	app, share := t.TempDir(), t.TempDir()
	if tags := ShareTags(share, app); tags != nil {
		t.Errorf("untagged ArtiTail: %v", tags)
	}
	keepTags(app, []string{AppTag})
	if tags := ShareTags(share, app); !slices.Equal(tags, []string{ShareTag}) {
		t.Errorf("first join, the app tagged: %v", tags)
	}
	keepTags(share, []string{"tag:x"})
	if tags := ShareTags(share, app); !slices.Equal(tags, []string{"tag:x"}) {
		t.Errorf("its own: %v", tags)
	}
}

// Only the owner's page gets the policy (it names their login), never kept in a cache
func TestIsolationRoute(t *testing.T) {
	a, _, _ := newTestApp(t)
	a.Owner = func(r *http.Request) (bool, error) { return r.Header.Get("X-Owner") != "no", nil }
	a.Tailnet = func(*http.Request) (Tailnet, error) {
		return Tailnet{Login: "you@example.com", Nodes: []NodeTags{{Name: "artitail", Tagged: true}}}, nil
	}
	h := a.Handler(nil)
	if rec := do(h, "GET", "/api/isolation", "", "Sec-Fetch-Site", "same-origin", "X-Owner", "no"); rec.Code != 403 {
		t.Errorf("not the owner: %d", rec.Code)
	}
	if rec := do(h, "GET", "/api/isolation", ""); rec.Code != 403 {
		t.Errorf("not the page: %d", rec.Code)
	}
	rec := do(h, "GET", "/api/isolation", "", "Sec-Fetch-Site", "same-origin")
	if rec.Code != 200 || rec.Header().Get("Cache-Control") != "no-store" || !strings.Contains(rec.Body.String(), `"tagged":true`) ||
		!strings.Contains(rec.Body.String(), "you@example.com") {
		t.Errorf("%d %v %s", rec.Code, rec.Header(), rec.Body)
	}
	a.Tailnet = func(*http.Request) (Tailnet, error) { return Tailnet{}, errors.New("whois: no answer") }
	if rec := do(h, "GET", "/api/isolation", "", "Sec-Fetch-Site", "same-origin"); rec.Code != 503 || !strings.Contains(rec.Body.String(), "tailnet から") {
		t.Errorf("the tailnet not answering: %d %s", rec.Code, rec.Body) // not a disk error
	}
	a.Tailnet = nil // -dev: not there
	if rec := do(a.Handler(nil), "GET", "/api/isolation", "", "Sec-Fetch-Site", "same-origin"); rec.Code != 404 {
		t.Errorf("dev: %d", rec.Code)
	}
}
