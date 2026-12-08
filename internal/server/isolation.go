package server

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"tailscale.com/client/local"
)

// Keeping ArtiTail's nodes from the owner's other devices (optional, in the settings): the owner tags them in
// the admin console, and the tailnet policy (PolicyFor) lets the tags reach nothing. Then a leaked node key
// reaches ArtiTail alone.
const (
	AppTag   = "tag:artitail"       // the app and files nodes
	ShareTag = "tag:artitail-share" // the share node: Funnel on it alone
	// OwnerCap is the app capability the policy grants the owner: a tagged node belongs to no user to compare
	OwnerCap = "github.com/mh-mobile/artitail/cap/owner"
)

// NodeTags is what the tailnet says of one of ArtiTail's nodes.
type NodeTags struct {
	Name    string `json:"name"`
	Tagged  bool   `json:"tagged"`
	Lost    bool   `json:"lost,omitempty"`    // tagged before, not now: it reaches the owner's devices again
	Off     bool   `json:"off,omitempty"`     // not running (the share node while sharing is off): as last seen
	New     bool   `json:"new,omitempty"`     // never joined the tailnet yet
	Unknown bool   `json:"unknown,omitempty"` // its status couldn't be read
}

// Tailnet is what main reads from the tailnet for the settings: the nodes, the owner asking (the policy names
// them) and the other devices' tags (the policy keeps their rules).
type Tailnet struct {
	Nodes  []NodeTags
	Login  string
	Others []string
}

func (a *App) isolationRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/isolation", a.ownerOnly(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Sec-Fetch-Site") != "same-origin" && r.Header.Get(appHeader) == "" { // it names the owner's login
			http.Error(w, "this is done from the ArtiTail page only", http.StatusForbidden)
			return
		}
		tn, err := a.Tailnet(r)
		if err != nil {
			serverErr(w, r, "isolation", err)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		writeJSON(w, map[string]any{"nodes": tn.Nodes, "policy": PolicyFor(tn.Login, tn.Others, japanese(r))})
	}))
}

// PolicyFor is what the owner adds to the tailnet policy file: the two tags theirs, ArtiTail's nodes in no
// rule's src (so they reach nothing), Funnel on the share node only, the owner's capability, and tests the
// admin console runs on saving. A policy that doesn't save changes nothing.
func PolicyFor(login string, others []string, ja bool) string {
	q := func(s string) string { b, _ := json.Marshal(s); return string(b) }
	src := []string{q("autogroup:member")}
	for _, t := range others {
		src = append(src, q(t))
	}
	c := func(ja2, en string) string {
		if ja {
			return "// " + ja2
		}
		return "// " + en
	}
	L := q(login)
	return fmt.Sprintf(`%s
"tagOwners": {
	%q:       [%s],
	%q: [%s],
},
"grants": [
	%s
	%s
	{"src": [%s], "dst": [%q], "ip": ["443"], "app": {%q: [{}]}},
],
"nodeAttrs": [
	%s
	{"target": [%q], "attr": ["funnel"]},
],
"tests": [
	%s
	{"src": %q, "deny": [%s, %s]},
	{"src": %s, "accept": [%q]},
],
`,
		c("Tailscale の管理画面の Access controls で、ポリシーファイルに足します（同じ名前の項目がもうあれば、その中に）。",
			"Add these to the tailnet policy file (Access controls in the admin console), inside any of these sections it already has."),
		AppTag, L, ShareTag, L,
		c(`src が "*" のルールがあれば（acls も）、その "*" を [`+strings.Join(src, ", ")+`] に替えます（ほかの端末は今までどおり届き、ArtiTail はどの src にも入らないので、どこにも届きません）。古い "autogroup:members" があれば "autogroup:member" にそろえます。`,
			`In any rule whose src is "*" (in acls too), replace "*" with [`+strings.Join(src, ", ")+`]: your other devices reach what they did, and ArtiTail, in no src, reaches nothing. Write any old "autogroup:members" as "autogroup:member".`),
		c("タグを付けた ArtiTail の持ち主は、あなたです。", "You own the tagged ArtiTail."),
		L, AppTag, OwnerCap,
		c("公開リンク（Funnel）は、公開リンク用のノードだけに。", "Share links (Funnel) on the share node only."),
		ShareTag,
		c("保存するときに確かめます：ArtiTail からあなたの端末には届かず、あなたからは ArtiTail に届く。",
			"Checked when you save: ArtiTail can't reach your devices, and you reach ArtiTail."),
		AppTag, q(login+":22"), q(login+":443"), L, AppTag+":443")
}

// tagsFile keeps the tags a node was seen with. tsnet asks for no tags at each start, so a node tagged in the
// admin console that logs in again (its key expired) would come back as the owner's device, reaching all of
// theirs: with this file it asks for its tags again.
func tagsFile(dir string) string { return filepath.Join(dir, "artitail-tags") }

// SavedTags are the tags a node asks for when it logs in (tsnet.Server.AdvertiseTags).
func SavedTags(dir string) []string {
	b, _ := os.ReadFile(tagsFile(dir)) // none yet: asks for none, as tsnet does
	return strings.Fields(string(b))
}

// keepTags records a node's tags once it has some, and says whether it had some before and has none now.
// Tags taken off stay asked for: deleting the file lets the node join untagged again.
func keepTags(dir string, now []string) (lost bool) {
	now = slices.Sorted(slices.Values(now))
	was := SavedTags(dir)
	if len(now) == 0 || slices.Equal(was, now) {
		return len(now) == 0 && len(was) > 0
	}
	tmp := tagsFile(dir) + ".tmp"
	err := os.WriteFile(tmp, []byte(strings.Join(now, "\n")+"\n"), 0o600)
	if err == nil {
		err = os.Rename(tmp, tagsFile(dir))
	}
	if err != nil {
		log.Printf("tags: %v", err)
	}
	return false
}

// NodeStatus asks a node (lc; nil: not running) what it is now, and records its tags.
func NodeStatus(ctx context.Context, name, dir string, lc *local.Client) NodeTags {
	if lc == nil {
		_, err := os.Stat(dir)
		return NodeTags{Name: name, Tagged: len(SavedTags(dir)) > 0, Off: true, New: err != nil}
	}
	st, err := lc.StatusWithoutPeers(ctx)
	if err != nil || st.Self == nil {
		return NodeTags{Name: name, Unknown: true}
	}
	var tags []string
	if st.Self.Tags != nil {
		tags = st.Self.Tags.AsSlice()
	}
	lost := keepTags(dir, tags)
	if lost {
		log.Printf("%s: its tags are gone, so it reaches your other devices again: tag it in the admin console", name)
	}
	return NodeTags{Name: name, Tagged: len(tags) > 0, Lost: lost}
}

// PeerTags lists the tags of the other devices a node sees, but ArtiTail's own.
func PeerTags(ctx context.Context, lc *local.Client) []string {
	st, err := lc.Status(ctx)
	if err != nil {
		return nil
	}
	var tags []string
	for _, p := range st.Peer {
		if p.Tags == nil {
			continue
		}
		for _, t := range p.Tags.All() {
			if t != AppTag && t != ShareTag && !slices.Contains(tags, t) {
				tags = append(tags, t)
			}
		}
	}
	slices.Sort(tags)
	return tags
}
