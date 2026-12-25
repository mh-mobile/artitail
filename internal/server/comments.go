package server

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"artitail/internal/store"
)

const commentImageRoute = "GET /api/artifacts/{id}/comments/{cid}/images/{n}"

// A comment with its pictures in base64; on a slow phone they take a while.
const commentBodyMax = 64<<10 + store.CommentMaxImages*(store.CommentImageMax*4/3+4)
const commentWait = 2 * time.Minute

// commentImageURLs are the open comments' pictures, by comment: for an agent that can't see the ones in the result.
func (a *App) commentImageURLs(id string, cs []store.Comment) map[string][]string {
	out := map[string][]string{}
	for _, c := range cs {
		for n := range c.Images {
			out[c.ID] = append(out[c.ID], fmt.Sprintf("%s/api/artifacts/%s/comments/%s/images/%d", a.AppURL, id, c.ID, n+1))
		}
	}
	return out
}

// What one get_artifact gives of the comments' pictures: a model takes only so much at once.
const (
	mcpImages    = 8
	mcpImageRoom = 6 << 20
)

// commentPictures are the open comments' pictures for an agent's model, each after a line saying whose it is, and
// those lines. The ones left out are said, with where to fetch them.
func (a *App) commentPictures(m *store.Meta, cs []store.Comment, urls map[string][]string) (out []mcp.Content, said []string) {
	n, size, left := 0, 0, 0
	for _, c := range cs {
		for i := range c.Images {
			if n == mcpImages {
				left++
				continue
			}
			b, err := a.Store.CommentImage(m, c.ID, i+1)
			if err != nil { // deleted meanwhile, or unreadable: its URL says so
				left++
				continue
			}
			if size+len(b) > mcpImageRoom {
				n = mcpImages // in order: none after it either
				left++
				continue
			}
			n, size = n+1, size+len(b)
			line := fmt.Sprintf("the owner's picture %d of %d on comment %s", i+1, c.Images, c.ID)
			said = append(said, line)
			out = append(out, &mcp.TextContent{Text: fmt.Sprintf("%s (%s):", line, urls[c.ID][i])},
				&mcp.ImageContent{Data: b, MIMEType: "image/jpeg"})
		}
	}
	if left > 0 {
		out = append(out, &mcp.TextContent{Text: fmt.Sprintf("%d more pictures on the comments aren't shown here: fetch them from comment_images.", left)})
	}
	return out, said
}

// commentRoutes: the owner writes, marks and deletes comments from the page.
func (a *App) commentRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/artifacts/{id}/comments", uiOnly(a.ownerOnly(func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			ID      string   `json:"id"` // the client's for it, optional: sent again (a retry), the same comment
			Version int      `json:"version"`
			At      *float64 `json:"at"`
			Node    string   `json:"node"`
			Edge    string   `json:"edge"`
			Text    string   `json:"text"`
			Images  [][]byte `json:"images"` // JPEGs, base64
		}
		if !decodeBodyOf(w, r, &in, commentBodyMax, commentWait) {
			return
		}
		m, err := a.Store.AddComment(r.PathValue("id"), in.ID, in.Version, store.Spot{At: in.At, Node: in.Node, Edge: in.Edge}, in.Text, a.whoami(r), in.Images...)
		if err != nil {
			a.httpErr(w, r, err)
			return
		}
		writeJSON(w, a.describe(r, m))
	})))
	// The nth picture of a comment. A bot's too, of what it made (botRoutes): its agent may read only an MCP result's
	// JSON, and the files host is closed to it (docs/security.md). Never changes under its URL.
	mux.HandleFunc(commentImageRoute, func(w http.ResponseWriter, r *http.Request) {
		n, _ := strconv.Atoi(r.PathValue("n"))
		node, bot := a.device(r)
		m, err := a.mayTouch(r.PathValue("id"), node, bot)
		var b []byte
		if err == nil {
			b, err = a.Store.CommentImage(m, r.PathValue("cid"), n)
		}
		if err != nil {
			w.Header().Set("Cache-Control", "no-store")
			a.httpErr(w, r, err)
			return
		}
		w.Header().Set("Cache-Control", "private, max-age=31536000, immutable")
		w.Header().Set("Content-Type", "image/jpeg")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Content-Security-Policy", "sandbox; default-src 'none'")
		http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(b))
	})
	mux.HandleFunc("PATCH /api/artifacts/{id}/comments/{cid}", uiOnly(a.ownerOnly(func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Done *bool `json:"done"`
		}
		if !decodeBody(w, r, &in) {
			return
		}
		if in.Done == nil { // {} would otherwise open a done comment again
			http.Error(w, words{"done（true か false）がありません", "done (true or false) is missing"}.in(r), http.StatusBadRequest)
			return
		}
		m, err := a.Store.SetCommentDone(r.PathValue("id"), r.PathValue("cid"), *in.Done)
		if err != nil {
			a.httpErr(w, r, err)
			return
		}
		writeJSON(w, a.describe(r, m))
	})))
	// {done, latest}: done takes it off the owner's list (until a new version); latest is the newest version they
	// saw (one published since isn't marked done unseen: 409). The owner's alone: a bot can't hide what it made.
	mux.HandleFunc("PATCH /api/artifacts/{id}/done", uiOnly(a.ownerOnly(func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Done   *bool `json:"done"`
			Latest int   `json:"latest"`
		}
		if !decodeBody(w, r, &in) {
			return
		}
		if in.Done == nil {
			http.Error(w, words{"done（true か false）がありません", "done (true or false) is missing"}.in(r), http.StatusBadRequest)
			return
		}
		m, err := a.Store.SetDone(r.PathValue("id"), in.Latest, *in.Done)
		if err != nil {
			a.httpErr(w, r, err)
			return
		}
		writeJSON(w, a.describe(r, m))
	})))
	// {kept}: among those the owner comes back to, or back on their list. Theirs alone, as done.
	mux.HandleFunc("PATCH /api/artifacts/{id}/kept", uiOnly(a.ownerOnly(func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Kept *bool `json:"kept"`
		}
		if !decodeBody(w, r, &in) {
			return
		}
		if in.Kept == nil {
			http.Error(w, words{"kept（true か false）がありません", "kept (true or false) is missing"}.in(r), http.StatusBadRequest)
			return
		}
		m, err := a.Store.SetKept(r.PathValue("id"), *in.Kept)
		if err != nil {
			a.httpErr(w, r, err)
			return
		}
		writeJSON(w, a.describe(r, m))
	})))
	// {version}: the owner saw that version (the viewer showed it). The latest, if unread, is read then; another
	// device's dot goes on its next list. The owner's alone: another member looking doesn't make it read.
	// {unread: true}: the latest unread again, as the owner asked (the app's list).
	mux.HandleFunc("POST /api/artifacts/{id}/seen", uiOnly(a.ownerOnly(func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Version int
			Unread  bool
		}
		if !decodeBody(w, r, &in) {
			return
		}
		set := func() error { return a.Store.SetSeen(r.PathValue("id"), in.Version) }
		if in.Unread {
			set = func() error { return a.Store.SetUnread(r.PathValue("id")) }
		}
		if err := set(); err != nil {
			a.httpErr(w, r, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})))
	// The open comments to the owner's agent waiting in wait_for_comments (mcp.go) for the artifact's project (or for
	// any), or the next one to wait. waiting: one is waiting now, or was a moment ago (it calls again after each wait).
	mux.HandleFunc("POST /api/artifacts/{id}/send", uiOnly(a.ownerOnly(func(w http.ResponseWriter, r *http.Request) {
		m, err := a.Store.Get(r.PathValue("id"))
		if err != nil {
			a.httpErr(w, r, err)
			return
		}
		if len(store.OpenComments(m)) == 0 {
			http.Error(w, words{"未対応のコメントがありません", "There are no open comments"}.in(r), http.StatusConflict)
			return
		}
		var ids []string
		for _, c := range store.OpenComments(m) {
			ids = append(ids, c.ID)
		}
		writeJSON(w, map[string]bool{"waiting": a.sent.add(m.ID, m.Project, ids...)})
	})))
	// Prepared for an MCP response, not proof of receipt or work begun. Only the owner sees it.
	mux.HandleFunc("GET /api/artifacts/{id}/delivery", a.ownerOnly(func(w http.ResponseWriter, r *http.Request) {
		m, err := a.Store.Get(r.PathValue("id"))
		if err != nil {
			a.httpErr(w, r, err)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		writeJSON(w, map[string]any{"delivery": a.sent.delivery(m)})
	}))
	// Whether the owner's agent waits in wait_for_comments, and whether the owner's stop holds; stop: the agents
	// are told to stop waiting, now or when they call again (the app's settings, the page's comments).
	mux.HandleFunc("GET /api/agents/waiting", a.ownerOnly(func(w http.ResponseWriter, r *http.Request) {
		waiting, recent, stopped := a.sent.status()
		writeJSON(w, map[string]bool{"waiting": waiting, "recent": recent, "stopped": stopped})
	}))
	mux.HandleFunc("POST /api/agents/stop", uiOnly(a.ownerOnly(func(w http.ResponseWriter, r *http.Request) {
		a.sent.stop()
		w.WriteHeader(http.StatusNoContent)
	})))
	mux.HandleFunc("DELETE /api/artifacts/{id}/comments/{cid}", uiOnly(a.ownerOnly(func(w http.ResponseWriter, r *http.Request) {
		m, err := a.Store.DeleteComment(r.PathValue("id"), r.PathValue("cid"))
		if err != nil {
			a.httpErr(w, r, err)
			return
		}
		writeJSON(w, a.describe(r, m))
	})))
}

// notResolvedWhy says, for each id of a publish's resolves not marked done, why: the caller may not mark them
// (may false), no comment has it, or it was done in an earlier version. nil for none.
func notResolvedWhy(m *store.Meta, not []string, may bool) map[string]string {
	if len(not) == 0 {
		return nil
	}
	why := map[string]string{}
	for _, id := range not {
		i := slices.IndexFunc(m.Comments, func(c store.Comment) bool { return c.ID == id })
		switch {
		case !may:
			why[id] = "only the owner's agents, or a bot on its own artifact, mark comments addressed"
		case i < 0:
			why[id] = "no comment with this id on this artifact (get_artifact lists the open ones)"
		case m.Comments[i].DoneIn == 0: // a retry's answer (request_id) for other ids, say
			why[id] = "not marked by this publish"
		case m.Comments[i].ByHand:
			why[id] = "the owner marked it done already"
		default:
			why[id] = fmt.Sprintf("already addressed in v%d", m.Comments[i].DoneIn)
		}
	}
	return why
}

// waits are the wait_for_comments calls under way, by who made them and their JSON-RPC id: a client that is interrupted
// may leave the request open and say so in one of its own (notifications/cancelled; the MCP TypeScript SDK does), which
// nothing else ties to the call, as there are no sessions. Two agents on one device may use the same id: both waits
// end then, with nothing, and the one still there calls again.
type waits struct{ m sync.Map } // *waitCall: its cancel

type waitCall struct{ node, id string }

// mcpWord is what a small MCP message says of itself: enough to know a wait, or the end of one.
type mcpWord struct {
	ID     json.RawMessage `json:"id"`
	Method string          `json:"method"`
	Params struct {
		Name      string          `json:"name"`
		RequestID json.RawMessage `json:"requestId"`
	} `json:"params"`
}

// heard reads body, a message from node about to be answered under ctx: a wait's ctx ends when its cancellation comes.
// The caller calls done after it.
func (w *waits) heard(ctx context.Context, node string, body []byte) (_ context.Context, done func()) {
	var in mcpWord
	if len(body) > 64<<10 || json.Unmarshal(body, &in) != nil { // neither of them is that long
		return ctx, func() {}
	}
	switch {
	case in.Method == "notifications/cancelled":
		w.m.Range(func(k, cancel any) bool {
			if c := k.(*waitCall); c.node == node && c.id == string(in.Params.RequestID) {
				cancel.(context.CancelFunc)()
			}
			return true
		})
	case in.Method == "tools/call" && in.Params.Name == "wait_for_comments":
		ctx, cancel := context.WithCancel(ctx)
		c := &waitCall{node, string(in.ID)}
		w.m.Store(c, cancel)
		return ctx, func() { w.m.Delete(c); cancel() }
	}
	return ctx, func() {}
}

// waitMax: the longest one wait_for_comments call waits (an MCP client gives up on a call after a minute or so).
// waitGap: how long after one ends an agent still counts as waiting: it calls again, a model's turn later.
// stopFor: how long the owner's stop holds for the calls that don't start a new wait (the skill waits 30 minutes
// at most without anything sent).
var waitMax, waitGap, stopFor = 30 * time.Second, 20 * time.Second, 30 * time.Minute

// sent: the ids of artifacts whose comments the owner sent, oldest first, each taken by one waiting agent: one that
// waits for its project, or for any.
// ponytail: in memory: a restart forgets them (the comments stay open, to send again); on disk if that matters.
type sent struct {
	mu      sync.Mutex
	queue   []sentID
	wake    chan struct{}        // closed when an id comes, or a stop
	waiting map[string]int       // calls waiting now, by the project they wait for (lower case; "": any)
	last    map[string]time.Time // when the last one for each ended
	// When the owner asked the agents to stop: every call is told so, one waiting and one an agent makes after
	// addressing comments, until one starts a new wait (the user asked it again) or stopFor passes. The calls
	// carry no agent's name (no sessions): a new wait lifts it for all.
	stopped    time.Time
	serial     uint64
	deliveries map[string]*delivery
}

type sentID struct {
	id, project string
	serial      uint64
}

type delivery struct {
	State      string     `json:"state"`
	Sent       time.Time  `json:"sent_at"`
	Dispatched *time.Time `json:"dispatched_at,omitempty"`
	Comments   []string   `json:"comments"`
	serial     uint64
}

// Only still-open comments from that send: new comments aren't labelled as sent. Finished sends expire
// after a day; waiting entries last as long as the queue. Both disappear on restart.
func (s *sent) delivery(m *store.Meta) *delivery {
	s.mu.Lock()
	defer s.mu.Unlock()
	d := s.deliveries[m.ID]
	if d == nil {
		return nil
	}
	if d.Dispatched != nil && time.Since(*d.Dispatched) > 24*time.Hour {
		delete(s.deliveries, m.ID)
		return nil
	}
	out := *d
	out.Comments = nil
	for _, c := range store.OpenComments(m) {
		if slices.Contains(d.Comments, c.ID) {
			out.Comments = append(out.Comments, c.ID)
		}
	}
	if len(out.Comments) == 0 {
		return nil
	}
	return &out
}

// takes: an agent waiting for want gets an artifact of project; one of none goes to any
func takes(want, project string) bool {
	return want == "" || project == "" || want == strings.ToLower(project)
}

// waitingFor: an agent that takes it waits now, or did a moment ago (it calls again), and no stop holds; the caller
// holds mu
func (s *sent) waitingFor(takes func(want string) bool) bool {
	if s.stoppedNow() {
		return false
	}
	for want, n := range s.waiting {
		if n > 0 && takes(want) {
			return true
		}
	}
	for want, t := range s.last {
		if time.Since(t) < waitGap && takes(want) {
			return true
		}
	}
	return false
}

func (s *sent) stoppedNow() bool { return !s.stopped.IsZero() && time.Since(s.stopped) < stopFor }

// status: whether an agent waits; recent: or did within stopFor (it may be addressing comments, to wait again);
// stopped: the owner's stop holds
func (s *sent) status() (waiting, recent, stopped bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	waiting, stopped = s.waitingFor(func(string) bool { return true }), s.stoppedNow()
	recent = waiting
	for _, t := range s.last {
		recent = recent || !stopped && time.Since(t) < stopFor
	}
	return waiting, recent, stopped
}

func (s *sent) stop() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.stopped = time.Now()
	s.wakeAll()
}

// wakeAll: every call waiting looks again; the caller holds mu
func (s *sent) wakeAll() {
	if s.wake != nil {
		close(s.wake)
		s.wake = nil
	}
}

// add queues id (of project) and says whether an agent that takes it is waiting
func (s *sent) add(id, project string, comments ...string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.deliveries == nil {
		s.deliveries = map[string]*delivery{}
	}
	for key, d := range s.deliveries {
		if d.Dispatched != nil && time.Since(*d.Dispatched) > 24*time.Hour {
			delete(s.deliveries, key)
		}
	}
	s.serial++
	s.deliveries[id] = &delivery{State: "queued", Sent: time.Now().UTC(), Comments: slices.Clone(comments), serial: s.serial}
	if i := slices.IndexFunc(s.queue, func(e sentID) bool { return e.id == id }); i >= 0 {
		s.queue[i] = sentID{id, project, s.serial} // a new send supersedes the previous one
	} else {
		s.queue = append(s.queue, sentID{id, project, s.serial})
	}
	s.wakeAll()
	return s.waitingFor(func(want string) bool { return takes(want, project) })
}

// taken: a send take gave out, as it was when taken (a resend after it is another)
type taken struct {
	id     string
	serial uint64
	sent   time.Time
}

// take waits up to d for ids and takes them all, those of project only when it isn't "" (the others stay for an
// agent that takes them); keep drops those with nothing left to do. start: a new wait the user asked for, which lifts
// the owner's stop. stop: the owner asked the agent to stop waiting.
func (s *sent) take(ctx context.Context, d time.Duration, start bool, project string, keep func(string) bool) (ids []string, stop bool) {
	got, stop := s.takeSome(ctx, d, start, project, 0, keep)
	for _, t := range got {
		ids = append(ids, t.id)
	}
	return ids, stop
}

// takeSome is take, max at most when it isn't 0 (the rest stay), each as it was when taken. d <= 0: one look, no
// wait (an MCP event poll).
func (s *sent) takeSome(ctx context.Context, d time.Duration, start bool, project string, max int, keep func(string) bool) (got []taken, stop bool) {
	want := strings.ToLower(strings.TrimSpace(project)) // as the store keeps it
	t := time.NewTimer(d)
	defer t.Stop()
	s.mu.Lock()
	if start {
		s.stopped = time.Time{}
	}
	if s.waiting == nil {
		s.waiting, s.last = map[string]int{}, map[string]time.Time{}
	}
	s.waiting[want]++
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		if s.waiting[want]--; s.waiting[want] == 0 {
			delete(s.waiting, want)
		}
		if ctx.Err() == nil { // gone (interrupted), it won't call again: not counted as waiting
			s.last[want] = time.Now()
		}
		s.mu.Unlock()
	}()
	for {
		s.mu.Lock()
		if s.stoppedNow() {
			s.mu.Unlock()
			return nil, true
		}
		if ctx.Err() != nil { // the agent gone: what is sent stays for the next
			s.mu.Unlock()
			return nil, false
		}
		got = nil
		var picked []sentID
		s.queue = slices.DeleteFunc(s.queue, func(e sentID) bool {
			// one of another project (or none), while an agent of its own waits: left for that one
			own := strings.ToLower(e.project)
			if (max <= 0 || len(picked) < max) && takes(want, e.project) && (want == own || s.waiting[own] == 0 && time.Since(s.last[own]) >= waitGap) {
				picked = append(picked, e)
				return true
			}
			return false
		})
		if s.wake == nil {
			s.wake = make(chan struct{})
		}
		wake := s.wake
		s.mu.Unlock()
		valid := make([]bool, len(picked))
		for i, e := range picked {
			valid[i] = keep(e.id) // store reads outside the queue lock
		}
		// Commit the batch together, after all store reads: interruption while validating a later item
		// must not consume the earlier ones. A resend wins over this batch's older serial.
		s.mu.Lock()
		stopped := s.stoppedNow()
		interrupted := ctx.Err() != nil || stopped
		var retry []sentID
		now := time.Now().UTC()
		for i, e := range picked {
			d := s.deliveries[e.id]
			if d == nil || d.serial != e.serial {
				continue
			}
			if !valid[i] {
				delete(s.deliveries, e.id)
			} else if interrupted {
				retry = append(retry, e)
			} else {
				d.State, d.Dispatched = "dispatched", &now
				got = append(got, taken{e.id, e.serial, d.Sent})
			}
		}
		if len(retry) > 0 {
			s.queue = append(retry, s.queue...)
			s.wakeAll()
		}
		s.mu.Unlock()
		if interrupted {
			return nil, stopped
		}
		if len(got) > 0 || d <= 0 {
			return got, false
		}
		select {
		case <-wake:
		case <-t.C:
			return nil, false
		case <-ctx.Done():
			return nil, false
		}
	}
}

// subscribe: an MCP event subscription starts (its first poll): like a wait the user asked for, it lifts the owner's
// stop, and project counts as waiting from now (each later poll is a take)
func (s *sent) subscribe(project string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.stopped = time.Time{}
	if s.last == nil {
		s.waiting, s.last = map[string]int{}, map[string]time.Time{}
	}
	s.last[strings.ToLower(strings.TrimSpace(project))] = time.Now()
}
