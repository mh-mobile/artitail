package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"artitail/internal/store"
)

// faults serves a test's requests as the network, a crash and a restart treat them: the next one may be answered,
// done with its answer lost (the client sees the connection drop), refused before it's done (503), or stopped
// between its version's folder and its meta (a crash: the connection drops, and the server starts again). A restart
// is another App on a new Store of the same folder; the old one is never used again.
type faults struct {
	mu    sync.Mutex
	app   *App
	h     http.Handler
	next  int
	lost  *httptest.ResponseRecorder // what the server answered the last request whose answer was lost
	crash string                     // the folder whose next sync stops the server (cleared then)
}

const (
	answered = iota
	faultLost
	faultDown
	faultCrash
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

// A crash between a version's folder and its meta: nothing is published, the folder goes at the start, and the
// retry makes the version.
func TestFaultsCrashBeforeMeta(t *testing.T) {
	r := newRun(t)
	r.do(t, r.agent(), faultCrash)
	if _, err := os.Stat(filepath.Join(r.dir, r.id, "v2")); len(r.pending) != 1 || err == nil {
		t.Fatalf("not stopped there: %d pending, v2 %v", len(r.pending), err)
	}
	r.end(t)
	if fmt.Sprint(r.made, r.versions(t)) != "map[agent-1:2] [1 2]" {
		t.Errorf("made %v, versions %v", r.made, r.versions(t))
	}
}

// Saved over an agent's versions, its answer lost: do holds what they addressed to be open again, and what the owner
// marked done to stay so
func TestFaultsSavedOver(t *testing.T) {
	r := newRun(t)
	for range 3 {
		r.do(t, r.comment(), answered)
	}
	r.do(t, r.agent(), answered)
	r.do(t, r.over(t), faultLost)
	r.end(t)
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
		if len(ops) > 40 {
			ops = ops[:40]
		}
		r := newRun(t)
		for _, b := range ops {
			mode := int(b/9) % 4
			switch b % 9 {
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
				r.deleteOne(t, int(b/9))
			case 8:
				r.do(t, r.over(t), mode)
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
	over     int // a save's over
}

var (
	appIs   = []string{appHeader, "1", "X-Node", "phone"}
	agentIs = []string{"X-Agent", "1", "X-Node", "mac"}
)

func newRun(t testing.TB) *run {
	r := &run{f: &faults{}, dir: t.TempDir(), made: map[string]int{}, ops: map[string]*frozen{}, base: map[int]int{}, deleted: map[int]bool{}}
	// The disk's syncs aren't what is tested (they'd take ~10 ms each): all done at once, but the one a crash stops at
	sync := store.SyncFile
	t.Cleanup(func() { store.SyncFile = sync })
	r.f.mu.Lock() // the server's goroutines read it after it (start, ServeHTTP)
	store.SyncFile = func(f *os.File, full bool) error {
		r.f.mu.Lock()
		stop := r.f.crash != "" && f.Name() == r.f.crash
		if stop {
			r.f.crash = ""
		}
		r.f.mu.Unlock()
		if stop {
			panic(http.ErrAbortHandler)
		}
		return nil
	}
	r.f.mu.Unlock()
	r.srv = httptest.NewServer(r.f)
	t.Cleanup(r.srv.Close)
	r.f.start(t, r.dir, r.srv.URL)
	r.client = &http.Client{Transport: &http.Transport{DisableKeepAlives: true}}                                                                    // a request a dropped connection ended isn't sent again by itself
	tr := &mcp.StreamableClientTransport{Endpoint: r.srv.URL + "/mcp", HTTPClient: &http.Client{Transport: withHeaders([]string{"X-Node", "mac"})}} // the owner's agent: it may say what it resolves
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
func (r *run) save() *frozen { return r.saveOver(r.seen, 0) }

// over: the app's draft saved over the latest, an agent's since the version it shows (the owner said so): its
// base_version the latest, over the one it shows. Before it the owner marks every other comment done, and their agent
// publishes a version that addresses the rest: those are open again, nothing newer than the one it shows is said to
// address one; those the owner marked stay done (do).
func (r *run) over(t testing.TB) *frozen {
	vs := r.versions(t)
	if r.seen >= vs[len(vs)-1] {
		return r.save()
	}
	for i, c := range r.cids {
		if _, err := r.f.app.Store.SetCommentDone(r.id, c, i%2 == 0); err != nil && !errors.Is(err, store.ErrNotFound) { // one sent and not there yet: none to mark
			t.Fatal(err)
		}
	}
	r.n++
	key := fmt.Sprintf("resolves-%d", r.n)
	b, ct := form([]string{"id", r.id, "keep_files", "true", "resolves", strings.Join(r.cids, ",")}, "k.txt", key)
	code, body := r.send(t, &frozen{key: key, body: b.String(), ct: ct, hdr: []string{"X-Node", "mac"}}, answered)
	var out struct{ Version int }
	if json.Unmarshal(body, &out); code != 200 {
		t.Fatalf("%s: %d %s", key, code, body)
	}
	r.made[key] = out.Version
	return r.saveOver(out.Version, r.seen)
}

func (r *run) saveOver(base, over int) *frozen {
	r.n++
	key := fmt.Sprintf("save-%d", r.n)
	fields := []string{"id", r.id, "entry", "b.canvas", "keep_files", "true", "base_version", fmt.Sprint(base)}
	if over != 0 {
		fields = append(fields, "over", fmt.Sprint(over))
	}
	b, ct := form(fields, "b.canvas", boardSaying(key), "k.txt", key)
	return &frozen{"save", key, base, b.String(), ct, appIs, over}
}

// agent: an agent's curl, a new version from whatever is there (no base_version), keyed
func (r *run) agent() *frozen {
	r.n++
	key := fmt.Sprintf("agent-%d", r.n)
	b, ct := form([]string{"id", r.id, "keep_files", "true"}, "k.txt", key)
	return &frozen{"agent", key, 0, b.String(), ct, agentIs, 0}
}

// comment: the page's comment on v1 (never deleted here), with its id
func (r *run) comment() *frozen {
	r.n++
	cid := fmt.Sprintf("%08x", r.n)
	r.cids = append(r.cids, cid)
	return &frozen{"comment", cid, 0, fmt.Sprintf(`{"id":%q,"version":1,"text":"c %d"}`, cid, r.n), "application/json", page, 0}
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
// would have had (code 0 for the client); stopped by a crash, code 0 (one that synced nothing is answered)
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
	if mode == faultCrash {
		r.f.next, r.f.crash = answered, filepath.Join(r.dir, r.id)
	}
	r.f.mu.Unlock()
	res, err := r.client.Do(req)
	r.f.mu.Lock()
	crashed := mode == faultCrash && r.f.crash == ""
	r.f.crash = ""
	r.f.mu.Unlock()
	if crashed {
		if err == nil {
			res.Body.Close()
			t.Fatalf("%s: answered though stopped", o.key)
		}
		return 0, nil
	}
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
	if v, had := r.made[o.key]; had && !r.deleted[v] { // sent again: it writes nothing, whatever was done to the comments since
		was := r.turned(t)
		defer func() {
			if now := r.state(t); now != was {
				t.Fatalf("%s sent again changed the artifact:\n%s\n%s", o.key, was, now)
			}
		}()
	}
	m, err := r.f.app.Store.Get(r.id)
	if err != nil {
		t.Fatal(err)
	}
	code, body := r.send(t, o, mode)
	if mode == faultDown || code == 0 { // not done: sent again later
		r.pending = append(r.pending, o)
		if mode == faultCrash {
			r.restart(t)
		}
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
		if o.kind == "save" && out.Artifact.Version < r.latest {
			t.Fatalf("%s: answered latest v%d after v%d", o.key, out.Artifact.Version, r.latest)
		}
		if o.kind == "agent" && out.Artifact.Version != out.Version { // v0.106's answer: its version is the artifact's
			t.Fatalf("%s: answered the artifact at v%d for v%d", o.key, out.Artifact.Version, out.Version)
		}
		if i := slices.IndexFunc(out.Artifact.Comments, func(c store.Comment) bool { return c.DoneIn > o.over && !c.ByHand }); o.over != 0 && !had && i >= 0 {
			t.Fatalf("%s saved over v%d as v%d: %+v still addressed", o.key, o.over, out.Version, out.Artifact.Comments[i])
		}
		for i, c := range m.Comments { // as they were before it, in the same order
			if now := out.Artifact.Comments[i]; !had && c.ByHand && (now.DoneIn == 0 || !now.ByHand) {
				t.Fatalf("%s as v%d: %+v, marked done by the owner, is %+v", o.key, out.Version, c, now)
			}
		}
		r.made[o.key], r.ops[o.key] = out.Version, o
		if o.kind == "save" {
			r.latest, r.base[out.Version] = out.Artifact.Version, o.base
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

// state: the comments, what is unread and the versions, as they are kept
func (r *run) state(t testing.TB) string {
	m, err := r.f.app.Store.Get(r.id)
	if err != nil {
		t.Fatal(err)
	}
	return fmt.Sprintf("%+v unseen %d %v", m.Comments, m.Unseen, r.versions(t))
}

// turned: each comment marked the other way (done, or open again), and the state then
func (r *run) turned(t testing.TB) string {
	m, err := r.f.app.Store.Get(r.id)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range m.Comments {
		if _, err := r.f.app.Store.SetCommentDone(r.id, c.ID, c.DoneIn == 0); err != nil {
			t.Fatal(err)
		}
	}
	return r.state(t)
}

// mcpPublish: an agent's publish_artifact with request_id, then the same again (its answer, say, lost)
func (r *run) mcpPublish(t testing.TB) {
	r.n++
	key := fmt.Sprintf("mcp-%d", r.n)
	args := map[string]any{"id": r.id, "project": "", "keep_files": true, "request_id": key, "files": []map[string]any{{"path": "k.txt", "content": key}}}
	m, err := r.f.app.Store.Get(r.id)
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Comments) > 0 {
		args["resolves"] = []string{m.Comments[0].ID}
	}
	var first, again PublishOut
	was := ""
	for i, out := range []*PublishOut{&first, &again} {
		if i == 1 {
			was = r.turned(t) // what it resolved, open again since
		}
		res, err := r.mcp.CallTool(context.Background(), &mcp.CallToolParams{Name: "publish_artifact", Arguments: args})
		if err != nil || res.IsError {
			t.Fatalf("%s: %v %+v", key, err, res)
		}
		json.Unmarshal([]byte(res.Content[0].(*mcp.TextContent).Text), out)
	}
	if again.Version != first.Version {
		t.Fatalf("%s: v%d, again v%d", key, first.Version, again.Version)
	}
	if now := r.state(t); now != was {
		t.Fatalf("%s sent again changed the artifact:\n%s\n%s", key, was, now)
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
	ents, _ := os.ReadDir(filepath.Join(r.dir, r.id)) // a crash's version folder went at the start
	for _, e := range ents {
		var n int
		if _, err := fmt.Sscanf(e.Name(), "v%d", &n); err == nil && !slices.Contains(r.versions(t), n) {
			t.Errorf("%s: no meta lists it", e.Name())
		}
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
