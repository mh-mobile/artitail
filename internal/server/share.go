package server

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"artitail/internal/store"
)

// Share links show one version of an artifact to people outside the tailnet. They are served by a third
// node (<hostname>-share) through Tailscale Funnel, which answers only /s/<token>/...: never the app, API
// or MCP. Records live in <data>/.shares.json (not in backups); the token is kept so a link can be copied again.

type Share struct {
	Token     string    `json:"token"`
	ID        string    `json:"id"`
	Version   int       `json:"version"` // pinned: a later publish doesn't change what the link shows
	Created   time.Time `json:"created"`
	Expires   time.Time `json:"expires,omitzero"` // zero: never
	CreatedBy string    `json:"created_by"`
	Note      string    `json:"note,omitempty"` // who it's for; only listed in the app, never shown on the link
	// PageTitle: the artifact's title as the link was made, which its page shows: a title edited later (for the
	// tailnet) doesn't reach those holding the link. Links from before it show the entry's name instead.
	PageTitle string `json:"page_title,omitempty"`
	// Key: of the request that made it (its Idempotency-Key, and what it asked for): sent again, its answer lost, it
	// gets this link, not another. Kept in the file only
	Key string `json:"key,omitempty"`
}

func (s Share) Expired() bool { return !s.Expires.IsZero() && time.Now().After(s.Expires) }

// Shares is the list, held in memory (public requests never read the disk to look a token up).
type Shares struct {
	mu   sync.Mutex
	file string
	list []Share
	// dirty: the file still holds links revoked here (writing it failed), or may again after a power loss (its
	// sync failed). Each write saves the whole list, so the next that works drops them; until then a revoke or
	// delete writes even when nothing is left to drop here.
	dirty bool
}

// save writes list as the file and, once it's there, keeps it as the list. One written but not synced (a power
// loss may bring back the old file, with links revoked since) is written again with the next change: dirty.
func (s *Shares) save(list []Share) error {
	err := store.WriteJSONSynced(s.file, list)
	if err != nil && !errors.Is(err, store.ErrUnsynced) {
		return err
	}
	s.list, s.dirty = list, err != nil
	return nil
}

func LoadShares(file string) (*Shares, error) {
	s := &Shares{file: file}
	b, err := os.ReadFile(file)
	if errors.Is(err, fs.ErrNotExist) {
		return s, nil
	} else if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(b, &s.list); err != nil {
		// Sharing is optional: never let it stop the app. Kept aside, and its links stop working (fail closed).
		log.Printf("shares: %s is unreadable (%v); moved to .bad, starting with none", file, err)
		s.list = nil
		os.Rename(file, file+".bad")
		return s, nil
	}
	return s, nil
}

// Add makes a link; one the same request made (Key), still there, is its answer.
func (s *Shares) Add(sh Share) (Share, error) {
	b := make([]byte, 16)
	rand.Read(b)
	sh.Token = base64.RawURLEncoding.EncodeToString(b)
	s.mu.Lock()
	defer s.mu.Unlock()
	if i := slices.IndexFunc(s.list, func(x Share) bool { return sh.Key != "" && x.Key == sh.Key && !x.Expired() }); i >= 0 {
		return s.list[i], nil
	}
	if err := s.save(append(slices.Clip(s.list), sh)); err != nil {
		return Share{}, err
	}
	return sh, nil
}

func (s *Shares) Find(token string) (Share, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := slices.IndexFunc(s.list, func(sh Share) bool { return sh.Token == token })
	if i < 0 {
		return Share{}, false
	}
	return s.list[i], true
}

// List returns the shares of artifact id, or all for "", newest first.
func (s *Shares) List(id string) []Share {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []Share{}
	for _, sh := range slices.Backward(s.list) {
		if id == "" || sh.ID == id {
			out = append(out, sh)
		}
	}
	return out
}

// Forget drops the links to version v of artifact id (v 0: all of its versions). Store calls it on delete.
func (s *Shares) Forget(id string, v int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	list := slices.DeleteFunc(slices.Clone(s.list), func(sh Share) bool { return sh.ID == id && (v == 0 || sh.Version == v) })
	if len(list) == len(s.list) && !s.dirty {
		return nil
	}
	return s.save(list) // on an error the links stay, and so does what they show
}

// SetNote changes a link's note.
func (s *Shares) SetNote(token, note string) (Share, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := slices.IndexFunc(s.list, func(sh Share) bool { return sh.Token == token })
	if i < 0 {
		return Share{}, store.ErrNotFound
	}
	list := slices.Clone(s.list)
	list[i].Note = note
	if err := s.save(list); err != nil {
		return Share{}, err
	}
	return list[i], nil
}

// cleanNote trims a note and keeps it short (it's listed with every link).
func cleanNote(s string) string {
	r := []rune(strings.TrimSpace(s))
	return string(r[:min(len(r), 200)])
}

// Remove revokes a link. It stops working even if that can't be saved (fails closed); the error says it
// would come back at the next start, and revoking it again tries to save again.
func (s *Shares) Remove(token string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	list := slices.DeleteFunc(slices.Clone(s.list), func(sh Share) bool { return sh.Token == token })
	if len(list) == len(s.list) && !s.dirty {
		return store.ErrNotFound
	}
	s.list = list
	if err := s.save(list); err != nil {
		s.dirty = true
		return err
	}
	return nil
}

// shareStatus is the share node's status as r may see it: its login link only for the owner (whoever opens it
// first could otherwise sign the node in to their own account).
func (a *App) shareStatus(r *http.Request) ShareStatus {
	st := a.Share.Status()
	if !a.isOwner(r) {
		st.AuthURL = ""
	}
	return st
}

// shareRoutes adds the app's share API (tailnet only, behind csrfGuard). No MCP tool makes links: publishing
// to the internet is a person's choice, made in the UI, and the owner's: only the status is open to others.
func (a *App) shareRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/share", func(w http.ResponseWriter, r *http.Request) { writeJSON(w, a.shareStatus(r)) })
	mux.HandleFunc("POST /api/share", uiOnly(a.ownerOnly(func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			On bool `json:"on"`
		}
		if !decodeBody(w, r, &in) {
			return
		}
		if err := a.Share.Set(in.On); err != nil && !in.On {
			audit(a.whoami(r), "turned sharing off (not saved)")
			log.Printf("share: %v", err)
			if errors.Is(err, store.ErrSettings) { // nor on again then, as it can't be read
				http.Error(w, words{"公開リンクは止めました。ただ、" + store.ErrSettings.Ja, "Share links are off now. " + store.ErrSettings.En}.in(r), http.StatusInternalServerError)
				return
			}
			http.Error(w, words{"設定を保存できませんでした。いまは止めましたが、再起動するとまたオンになります", "Couldn't save the setting. Share links are off now, but come back on at the next restart"}.in(r), http.StatusInternalServerError)
			return
		} else if err != nil {
			a.httpErr(w, r, err)
			return
		}
		audit(a.whoami(r), "turned sharing %s", map[bool]string{true: "on", false: "off"}[in.On])
		writeJSON(w, a.shareStatus(r))
	})))
	mux.HandleFunc("GET /api/shares", a.ownerOnly(func(w http.ResponseWriter, r *http.Request) {
		out := []shareOut{}
		for _, sh := range a.Shares.List(r.URL.Query().Get("id")) {
			out = append(out, a.describeShare(sh))
		}
		writeJSON(w, map[string]any{"shares": out, "status": a.shareStatus(r)})
	}))
	// JSON {version (0: latest, pinned now), days (0: never, 1, 7, 30), note?}. Idempotency-Key: once, though sent again
	mux.HandleFunc("POST /api/artifacts/{id}/shares", uiOnly(a.ownerOnly(func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Version int    `json:"version"`
			Days    int    `json:"days"`
			Note    string `json:"note"`
		}
		if !decodeBody(w, r, &in) {
			return
		}
		if st := a.Share.Status(); !st.On { // a link made now would have no URL to give
			http.Error(w, words{"公開リンクがオフです。設定でオンにしてから作ってください", "Share links are off. Turn them on in Settings first"}.in(r), http.StatusConflict)
			return
		} else if st.State != "on" { // on, but not serving: not yet (a login, an approval) or not any more (an error)
			http.Error(w, words{"公開リンクの準備ができていません。設定で状態を確かめてください", "Share links aren't ready: see their state in Settings"}.in(r), http.StatusConflict)
			return
		}
		if !slices.Contains([]int{0, 1, 7, 30}, in.Days) {
			http.Error(w, "days must be 0, 1, 7 or 30", http.StatusBadRequest)
			return
		}
		m, err := a.Store.Get(r.PathValue("id"))
		if err != nil {
			a.httpErr(w, r, err)
			return
		}
		v, ok := m.At(in.Version)
		if !ok || in.Version < 0 {
			a.httpErr(w, r, store.ErrNotFound)
			return
		}
		now := time.Now()
		sh := Share{ID: m.ID, Version: v.Version, Created: now, CreatedBy: a.whoami(r), Note: cleanNote(in.Note), PageTitle: m.Title}
		if k := r.Header.Get("Idempotency-Key"); k != "" {
			sh.Key = fmt.Sprintf("%x", sha256.Sum256(fmt.Appendf(nil, "%q %q %d %d %q", k, sh.ID, in.Version, in.Days, sh.Note)))
		}
		if in.Days > 0 {
			sh.Expires = now.AddDate(0, 0, in.Days)
		}
		// Under the store lock, which deleting holds while it drops the links: none is added to what is being
		// deleted (it would outlive it, and show it again if a backup brings it back)
		added := false
		a.Store.InArtifact(sh.ID, sh.Version, func() { sh, err = a.Shares.Add(sh); added = true })
		if !added {
			a.httpErr(w, r, store.ErrNotFound)
			return
		} else if err != nil {
			serverErr(w, r, "share", err)
			return
		}
		audit(a.whoami(r), "made share link %s… to %s v%d", sh.Token[:4], sh.ID, sh.Version)
		writeJSON(w, a.describeShare(sh))
	})))
	// JSON {note}: the only thing about a link that can change
	mux.HandleFunc("PATCH /api/shares/{token}", a.ownerOnly(func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Note string `json:"note"`
		}
		if !decodeBody(w, r, &in) {
			return
		}
		sh, err := a.Shares.SetNote(r.PathValue("token"), cleanNote(in.Note))
		if errors.Is(err, store.ErrNotFound) {
			a.httpErr(w, r, err)
			return
		} else if err != nil {
			serverErr(w, r, "share", err)
			return
		}
		writeJSON(w, a.describeShare(sh))
	}))
	mux.HandleFunc("DELETE /api/shares/{token}", a.ownerOnly(func(w http.ResponseWriter, r *http.Request) {
		err := a.Shares.Remove(r.PathValue("token"))
		if errors.Is(err, store.ErrNotFound) {
			a.httpErr(w, r, err)
			return
		}
		audit(a.whoami(r), "revoked share link %s…", r.PathValue("token")[:min(4, len(r.PathValue("token")))])
		if err != nil {
			log.Printf("share: %v", err)
			http.Error(w, words{"ディスクに保存できませんでした。いまは開けませんが、再起動するとまた開けるようになります", "Couldn't save to disk. The link doesn't open now, but will again after a restart"}.in(r), http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))
}

type shareOut struct {
	Share
	URL     string `json:"url,omitempty"` // empty while sharing is off
	Title   string `json:"title,omitempty"`
	Expired bool   `json:"expired,omitempty"`
	Gone    bool   `json:"gone,omitempty"` // the artifact or version was deleted
}

func (a *App) describeShare(sh Share) shareOut {
	sh.Key = ""
	o := shareOut{Share: sh, Expired: sh.Expired(), Gone: true}
	if m, err := a.Store.Get(sh.ID); err == nil {
		_, ok := m.At(sh.Version)
		o.Title, o.Gone = m.Title, !ok
	}
	if u := a.Share.URL(); u != "" {
		o.URL = u + "/s/" + sh.Token + "/"
	}
	return o
}
