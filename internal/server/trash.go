package server

import (
	"net/http"
)

// trashRoutes show what was deleted and put it back, or remove it for good (Store.PurgeOld does after
// store.TrashKeep): the owner's, in the settings. Only a whole artifact goes there, not one version of it.
func (a *App) trashRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/trash", a.ownerOnly(func(w http.ResponseWriter, r *http.Request) {
		list, err := a.Store.Trash()
		if err != nil {
			serverErr(w, r, "trash", err)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		writeJSON(w, map[string]any{"trash": list})
	}))
	// Answers 204 (the page and app read the list again)
	mux.HandleFunc("POST /api/trash/{key}/restore", uiOnly(a.ownerOnly(func(w http.ResponseWriter, r *http.Request) {
		m, err := a.Store.Restore(r.PathValue("key"))
		if err != nil {
			a.httpErr(w, r, err)
			return
		}
		audit(a.whoami(r), "put back %s from the trash", m.ID)
		w.WriteHeader(http.StatusNoContent)
	})))
	mux.HandleFunc("DELETE /api/trash/{key}", uiOnly(a.ownerOnly(func(w http.ResponseWriter, r *http.Request) {
		if err := a.Store.Purge(r.PathValue("key")); err != nil {
			a.httpErr(w, r, err)
			return
		}
		audit(a.whoami(r), "removed %s from the trash for good", r.PathValue("key"))
		w.WriteHeader(http.StatusNoContent)
	})))
}
