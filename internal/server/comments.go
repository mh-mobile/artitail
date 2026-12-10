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
var waitMax, waitGap = 30 * time.Second, 20 * time.Second

// sent: the ids of artifacts whose comments the owner sent, oldest first, each taken by one waiting agent.
// ponytail: in memory: a restart forgets them (the comments stay open, to send again); on disk if that matters.
type sent struct {
	mu      sync.Mutex
	ids     []string
	wake    chan struct{} // closed when an id comes
	waiting int           // calls waiting now
	last    time.Time     // when the last one ended
}

// add queues id and says whether an agent is waiting
func (s *sent) add(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !slices.Contains(s.ids, id) {
		s.ids = append(s.ids, id)
	}
	if s.wake != nil {
		close(s.wake)
		s.wake = nil
	}
	return s.waiting > 0 || time.Since(s.last) < waitGap
}

// take waits up to d for ids and takes them all; keep drops those with nothing left to do.
func (s *sent) take(ctx context.Context, d time.Duration, keep func(string) bool) []string {
	t := time.NewTimer(d)
	defer t.Stop()
	s.mu.Lock()
	s.waiting++
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		s.waiting--
		s.last = time.Now()
		s.mu.Unlock()
	}()
	for {
		s.mu.Lock()
		ids := s.ids
		s.ids = nil
		if s.wake == nil {
			s.wake = make(chan struct{})
		}
		wake := s.wake
		s.mu.Unlock()
		if ids = slices.DeleteFunc(ids, func(id string) bool { return !keep(id) }); len(ids) > 0 {
			return ids
		}
		select {
		case <-wake:
		case <-t.C:
			return nil
		case <-ctx.Done():
			return nil
		}
	}
}
