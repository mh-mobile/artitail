package server

import (
	"fmt"
	"net/http"
	"slices"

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
