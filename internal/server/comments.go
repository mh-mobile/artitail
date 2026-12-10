package server

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"sync"
	"time"

	"artitail/internal/store"
)

// commentRoutes: the owner writes, marks and deletes comments from the page.
func (a *App) commentRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/artifacts/{id}/comments", uiOnly(a.ownerOnly(func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Version int      `json:"version"`
			At      *float64 `json:"at"`
			Text    string   `json:"text"`
		}
		if !decodeBody(w, r, &in) {
			return
		}
		m, err := a.Store.AddComment(r.PathValue("id"), in.Version, in.At, in.Text, a.whoami(r))
		if err != nil {
			a.httpErr(w, r, err)
			return
		}
		writeJSON(w, a.describe(r, m))
	})))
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
	// The open comments to the owner's agent waiting in wait_for_comments (mcp.go), or the next one to wait.
	// waiting: one is waiting now, or was a moment ago (it calls again after each wait).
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
		writeJSON(w, map[string]bool{"waiting": a.sent.add(m.ID)})
	})))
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
		default:
			why[id] = fmt.Sprintf("already addressed in v%d", m.Comments[i].DoneIn)
		}
	}
	return why
}

// waitMax: the longest one wait_for_comments call waits (an MCP client gives up on a call after a minute or so).
// waitGap: how long after one ends an agent still counts as waiting: it calls again, a model's turn later.
// stopFor: how long the owner's stop holds for the calls that don't start a new wait (the skill waits 30 minutes
// at most without anything sent).
var waitMax, waitGap, stopFor = 30 * time.Second, 20 * time.Second, 30 * time.Minute

// sent: the ids of artifacts whose comments the owner sent, oldest first, each taken by one waiting agent.
// ponytail: in memory: a restart forgets them (the comments stay open, to send again); on disk if that matters.
type sent struct {
	mu      sync.Mutex
	ids     []string
	wake    chan struct{} // closed when an id comes, or a stop
	waiting int           // calls waiting now
	last    time.Time     // when the last one ended
	// When the owner asked the agents to stop: every call is told so, one waiting and one an agent makes after
	// addressing comments, until one starts a new wait (the user asked it again) or stopFor passes. The calls
	// carry no agent's name (no sessions): a new wait lifts it for all.
	stopped time.Time
}

// waitingNow: one waits now, or did a moment ago (it calls again), and no stop holds; the caller holds mu
func (s *sent) waitingNow() bool {
	return !s.stoppedNow() && (s.waiting > 0 || time.Since(s.last) < waitGap)
}

func (s *sent) stoppedNow() bool { return !s.stopped.IsZero() && time.Since(s.stopped) < stopFor }

// status: whether an agent waits; recent: or did within stopFor (it may be addressing comments, to wait again);
// stopped: the owner's stop holds
func (s *sent) status() (waiting, recent, stopped bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	waiting, stopped = s.waitingNow(), s.stoppedNow()
	return waiting, waiting || !stopped && !s.last.IsZero() && time.Since(s.last) < stopFor, stopped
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

// add queues id and says whether an agent is waiting
func (s *sent) add(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !slices.Contains(s.ids, id) {
		s.ids = append(s.ids, id)
	}
	s.wakeAll()
	return s.waitingNow()
}

// take waits up to d for ids and takes them all; keep drops those with nothing left to do. start: a new wait the
// user asked for, which lifts the owner's stop. stop: the owner asked the agent to stop waiting.
func (s *sent) take(ctx context.Context, d time.Duration, start bool, keep func(string) bool) (ids []string, stop bool) {
	t := time.NewTimer(d)
	defer t.Stop()
	s.mu.Lock()
	if start {
		s.stopped = time.Time{}
	}
	s.waiting++
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		s.waiting--
		if ctx.Err() == nil { // gone (interrupted), it won't call again: not counted as waiting
			s.last = time.Now()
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
		ids = s.ids
		s.ids = nil
		if s.wake == nil {
			s.wake = make(chan struct{})
		}
		wake := s.wake
		s.mu.Unlock()
		if ids = slices.DeleteFunc(ids, func(id string) bool { return !keep(id) }); len(ids) > 0 {
			return ids, false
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
