package server

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"artitail/internal/store"
)

// faults serves a test's requests as the network and a restart treat them: the next one may be answered, done with
// its answer lost (the client sees the connection drop), or refused before it's done (503). A restart is another App
// on a new Store of the same folder; the old one is never used again.
type faults struct {
	mu   sync.Mutex
	app  *App
	h    http.Handler
	next int
	lost *httptest.ResponseRecorder // what the server answered the last request whose answer was lost
}

const (
	answered = iota
	faultLost
	faultDown
)

func (f *faults) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	h, mode := f.h, f.next
	if strings.HasPrefix(r.URL.Path, "/api/") { // not the MCP client's own requests
		f.next = answered
	} else {
		mode = answered
	}
	f.mu.Unlock()
	switch mode {
	case faultDown:
		http.Error(w, "down a moment", http.StatusServiceUnavailable)
	case faultLost:
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, r)
		f.mu.Lock()
		f.lost = rec
		f.mu.Unlock()
		panic(http.ErrAbortHandler) // the connection drops: no answer
	default:
		h.ServeHTTP(w, r)
	}
}

// start (and restart) the server on dir: the owner is whoever isn't an agent (X-Agent), devices by X-Node.
func (f *faults) start(t testing.TB, dir, url string) {
	s, err := store.NewStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	a := &App{Store: s, AppURL: url, FilesURL: url + "/files"}
	a.Owner = func(r *http.Request) (bool, error) { return r.Header.Get("X-Agent") == "", nil }
	a.Node = func(r *http.Request) (string, bool) { return r.Header.Get("X-Node"), false }
	f.mu.Lock()
	f.app, f.h = a, a.Handler(a.MCPHandler())
	f.mu.Unlock()
}

// The answer lost after the version is made, a refusal before, an agent's version and a restart between: a retry
// gets the first one's result, with the artifact as it is now, and nothing is made twice. One deleted since is gone.
func TestFaultsLostAnswerAndRestart(t *testing.T) {
	r := newRun(t)
	r.do(t, r.save(), faultLost)
	r.do(t, r.agent(), answered)
	r.do(t, r.retry(), faultDown)
	r.restart(t)
	r.do(t, r.retry(), answered)
	r.do(t, r.comment(), faultLost)
	r.restart(t)
	r.do(t, r.retry(), answered)
	r.do(t, r.save(), faultLost)
	r.deleteOne(t, 2)
	r.do(t, r.retry(), answered)
	r.end(t)
	if fmt.Sprint(r.made, r.versions(t), r.seen) != "map[agent-2:3 save-1:2 save-4:4] [1 2 3] 3" {
		t.Errorf("made %v, versions %v, seen v%d", r.made, r.versions(t), r.seen)
	}
}

// Random runs of the app's board saves, an agent's publishes over HTTP (keyed) and MCP, comments with ids, answers
// lost, refusals, restarts and deleted versions. However they fall: a key makes one version at a time (an app's one
// ever: deleted, it is gone), every answer to a key names it, a save made from an older version than the latest is
// refused (nothing is silently reverted), and comment ids are each one comment.
func FuzzFaults(f *testing.F) {
	for seed := range uint64(6) {
		rnd, b := rand.New(rand.NewPCG(seed, 1)), make([]byte, 24)
		for i := range b {
			b[i] = byte(rnd.IntN(256))
		}
		f.Add(b)
	}
	f.Fuzz(func(t *testing.T, ops []byte) {
		if len(ops) > 40 { // each publish is synced to the disk
			ops = ops[:40]
		}
		r := newRun(t)
		for _, b := range ops {
			mode := int(b/8) % 3
			switch b % 8 {
			case 0, 1:
				r.do(t, r.save(), mode)
			case 2:
				if o := r.retry(); o != nil {
					r.do(t, o, mode)
				}
			case 3:
				r.do(t, r.agent(), mode)
			case 4:
				r.mcpPublish(t)
			case 5:
				r.do(t, r.comment(), mode)
			case 6:
				r.restart(t)
			case 7:
				r.deleteOne(t, int(b/8))
			}
		}
		r.end(t)
	})
}

// run is one sequence: the server, its clients' state, and what the server did (seen or not).
type run struct {
	f       *faults
	srv     *httptest.Server
	dir, id string
	client  *http.Client
	mcp     *mcp.ClientSession
	n       int
	seen    int       // the version the app shows: its drafts are made from it
	pending []*frozen // sent, not answered (lost, or refused before)
	// What the server did, whether the client heard it or not
	made    map[string]int // by key: the version it made
	ops     map[string]*frozen
	base    map[int]int // a save's version: the version it was made from
	deleted map[int]bool
	latest  int // the highest artifact.version answered: never goes back
	cids    []string
}

type frozen struct {
	kind     string // save, agent, comment
	key      string // Idempotency-Key, or the comment's id
	base     int
	body, ct string
	hdr      []string
}

var (
	appIs   = []string{appHeader, "1", "X-Node", "phone"}
	agentIs = []string{"X-Agent", "1", "X-Node", "mac"}
)

func newRun(t testing.TB) *run {
	r := &run{f: &faults{}, dir: t.TempDir(), made: map[string]int{}, ops: map[string]*frozen{}, base: map[int]int{}, deleted: map[int]bool{}}
	r.srv = httptest.NewServer(r.f)
	t.Cleanup(r.srv.Close)
	r.f.start(t, r.dir, r.srv.URL)
	r.client = &http.Client{Transport: &http.Transport{DisableKeepAlives: true}} // a request a dropped connection ended isn't sent again by itself
	tr := &mcp.StreamableClientTransport{Endpoint: r.srv.URL + "/mcp", HTTPClient: &http.Client{Transport: withHeaders(agentIs)}}
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "t", Version: "0"}, nil).Connect(context.Background(), tr, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cs.Close() })
	r.mcp = cs
	b, ct := form([]string{"title", "board"}, "b.canvas", boardSaying("first"), "k.txt", "first")
	code, out := r.send(t, &frozen{body: b.String(), ct: ct, hdr: appIs}, answered)
	var m struct{ Artifact store.Meta }
	if json.Unmarshal(out, &m); code != 200 {
		t.Fatalf("%d %s", code, out)
	}
	r.id, r.seen, r.latest = m.Artifact.ID, 1, 1
	return r
}

func boardSaying(s string) string {
	return `{"nodes":[{"id":"a","type":"text","x":0,"y":0,"width":260,"height":120,"text":"` + s + `"}],"edges":[]}`
}

// save: the app's draft of the version it shows, saved as the next (base_version), with its own key
func (r *run) save() *frozen {
	r.n++
	key := fmt.Sprintf("save-%d", r.n)
	b, ct := form([]string{"id", r.id, "entry", "b.canvas", "keep_files", "true", "base_version", fmt.Sprint(r.seen)}, "b.canvas", boardSaying(key), "k.txt", key)
	return &frozen{"save", key, r.seen, b.String(), ct, appIs}
}

// agent: an agent's curl, a new version from whatever is there (no base_version), keyed
func (r *run) agent() *frozen {
	r.n++
	key := fmt.Sprintf("agent-%d", r.n)
	b, ct := form([]string{"id", r.id, "keep_files", "true"}, "k.txt", key)
	return &frozen{"agent", key, 0, b.String(), ct, agentIs}
}

// comment: the page's comment on v1 (never deleted here), with its id
func (r *run) comment() *frozen {
	r.n++
	cid := fmt.Sprintf("%08x", r.n)
	r.cids = append(r.cids, cid)
	return &frozen{"comment", cid, 0, fmt.Sprintf(`{"id":%q,"version":1,"text":"c %d"}`, cid, r.n), "application/json", page}
}

// retry takes the oldest of those sent and not answered
func (r *run) retry() *frozen {
	if len(r.pending) == 0 {
		return nil
	}
	o := r.pending[0]
	r.pending = r.pending[1:]
	return o
}

// send sends o, exactly as it was sent before, and gives the server's answer: the client's, or, lost, the one it
// would have had (code 0 for the client)
func (r *run) send(t testing.TB, o *frozen, mode int) (int, []byte) {
	url := r.srv.URL + "/api/artifacts"
	if o.kind == "comment" {
		url += "/" + r.id + "/comments"
	}
	req, _ := http.NewRequest("POST", url, strings.NewReader(o.body))
	req.Header.Set("Content-Type", o.ct)
	for i := 0; i+1 < len(o.hdr); i += 2 {
		req.Header.Set(o.hdr[i], o.hdr[i+1])
	}
	if o.kind != "comment" && o.key != "" {
		req.Header.Set("Idempotency-Key", o.key)
	}
	r.f.mu.Lock()
	r.f.next = mode
	r.f.mu.Unlock()
	res, err := r.client.Do(req)
	if mode == faultLost {
		if err == nil {
			res.Body.Close()
			t.Fatalf("%s: answered though lost", o.key)
		}
		r.f.mu.Lock()
		defer r.f.mu.Unlock()
		return r.f.lost.Code, r.f.lost.Body.Bytes()
	}
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res.StatusCode, b
}

// do sends o under mode and holds the answer, heard or not, to what the server may say
func (r *run) do(t testing.TB, o *frozen, mode int) {
	t.Helper()
	code, body := r.send(t, o, mode)
	if mode == faultDown {
		r.pending = append(r.pending, o) // not done: sent again later
		return
	}
	var out struct {
		Artifact store.Meta
		Version  int
	}
	json.Unmarshal(body, &out)
	v, had := r.made[o.key]
	switch {
	case o.kind == "comment":
		if code != 200 || slices.IndexFunc(out.Artifact.Comments, func(c store.Comment) bool { return c.ID == o.key }) < 0 {
			t.Fatalf("comment %s: %d %s", o.key, code, body)
		}
	case code == 200:
		if had && !r.deleted[v] && out.Version != v {
			t.Fatalf("%s made v%d, then answered v%d", o.key, v, out.Version)
		}
		if had && r.deleted[v] && o.kind == "save" {
			t.Fatalf("%s: the app's v%d deleted since, published again as v%d", o.key, v, out.Version)
		}
		if out.Artifact.Version < r.latest {
			t.Fatalf("%s: answered latest v%d after v%d", o.key, out.Artifact.Version, r.latest)
		}
		r.latest, r.made[o.key], r.ops[o.key] = out.Artifact.Version, out.Version, o
		if o.kind == "save" {
			r.base[out.Version] = o.base
		}
	case code == 409 && o.kind == "save":
		if had && !r.deleted[v] {
			t.Fatalf("%s made v%d, then refused: %s", o.key, v, body)
		}
	case code == 410 && o.kind == "save":
		if !had || !r.deleted[v] {
			t.Fatalf("%s gone, though made %v (v%d)", o.key, had, v)
		}
	default:
		t.Fatalf("%s: %d %s", o.key, code, body)
	}
	if mode == faultLost {
		r.pending = append(r.pending, o)
		return
	}
	if o.kind == "save" && code == 200 {
		r.seen = out.Artifact.Version
	} else if o.kind == "save" { // refused: the app reads the latest again, and makes its next draft from it
		r.seen = r.versions(t)[len(r.versions(t))-1]
	}
}

// mcpPublish: an agent's publish_artifact with request_id, then the same again (its answer, say, lost)
func (r *run) mcpPublish(t testing.TB) {
	r.n++
	key := fmt.Sprintf("mcp-%d", r.n)
	args := map[string]any{"id": r.id, "project": "", "keep_files": true, "request_id": key, "files": []map[string]any{{"path": "k.txt", "content": key}}}
	var first, again PublishOut
	for _, out := range []*PublishOut{&first, &again} {
		res, err := r.mcp.CallTool(context.Background(), &mcp.CallToolParams{Name: "publish_artifact", Arguments: args})
		if err != nil || res.IsError {
			t.Fatalf("%s: %v %+v", key, err, res)
		}
		json.Unmarshal([]byte(res.Content[0].(*mcp.TextContent).Text), out)
	}
	if again.Version != first.Version {
		t.Fatalf("%s: v%d, again v%d", key, first.Version, again.Version)
	}
	r.made[key] = first.Version
}

func (r *run) restart(t testing.TB) { r.f.start(t, r.dir, r.srv.URL) }

// deleteOne: the owner deletes a version, v1 never (the comments are on it)
func (r *run) deleteOne(t testing.TB, pick int) {
	vs := r.versions(t)
	if len(vs) < 3 {
		return
	}
	v := vs[1+pick%(len(vs)-1)]
	m, err := r.f.app.Store.DeleteVersion(r.id, v)
	if err != nil {
		t.Fatal(err)
	}
	r.deleted[v], r.latest = true, min(r.latest, m.Version) // the latest deleted: the one before is
}

func (r *run) versions(t testing.TB) (out []int) {
	m, err := r.f.app.Store.Get(r.id)
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range m.Versions {
		out = append(out, v.Version)
	}
	return out
}

// end: what was sent is answered, then, after a restart, sent again (each its version's answer again), and the
// versions and comments held to what was done
func (r *run) end(t testing.TB) {
	for o := r.retry(); o != nil; o = r.retry() {
		r.do(t, o, answered)
	}
	r.restart(t)
	for k, o := range r.ops {
		if !r.deleted[r.made[k]] {
			r.do(t, o, answered)
		}
	}
	m, err := r.f.app.Store.Get(r.id)
	if err != nil {
		t.Fatal(err)
	}
	keys := map[string]int{} // by key, the versions it is in
	for _, v := range m.Versions {
		f, err := r.f.app.Store.Open(r.id, v.Version, "k.txt")
		if err != nil {
			t.Fatal(err)
		}
		k, _ := io.ReadAll(f)
		f.Close()
		keys[string(k)]++
		if b, ok := r.base[v.Version]; ok && slices.ContainsFunc(m.Versions, func(x store.VersionInfo) bool { return x.Version > b && x.Version < v.Version }) {
			t.Errorf("v%d, saved from v%d, followed another: %v", v.Version, b, r.versions(t))
		}
	}
	for k, v := range r.made {
		if n := keys[k]; n > 1 || n == 0 && !r.deleted[v] {
			t.Errorf("%s (v%d) is in %d versions", k, v, n)
		}
	}
	for _, c := range r.cids {
		if n := len(slices.DeleteFunc(slices.Clone(m.Comments), func(x store.Comment) bool { return x.ID != c })); n != 1 {
			t.Errorf("comment %s: %d of it", c, n)
		}
	}
	if len(m.Comments) != len(r.cids) {
		t.Errorf("%d comments, %d sent", len(m.Comments), len(r.cids))
	}
}
