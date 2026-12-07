package server

import (
	"net/http"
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
	mux.HandleFunc("DELETE /api/artifacts/{id}/comments/{cid}", uiOnly(a.ownerOnly(func(w http.ResponseWriter, r *http.Request) {
		m, err := a.Store.DeleteComment(r.PathValue("id"), r.PathValue("cid"))
		if err != nil {
			a.httpErr(w, r, err)
			return
		}
		writeJSON(w, a.describe(r, m))
	})))
}
