package main

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

// Comments are what the owner wants in the next version, written while looking at one. The owner's agent reads
// the open ones (get_artifact) and says which a new version addresses (publish_artifact's resolves). Only the
// owner writes them: an agent with tools acts on them, so they can't come from anyone else on the tailnet.
type Comment struct {
	ID      string    `json:"id"`
	Version int       `json:"version" jsonschema:"the version it was written on"`
	At      *float64  `json:"at,omitempty" jsonschema:"seconds into the video it's about"`
	Text    string    `json:"text"`
	By      string    `json:"by"`
	Created time.Time `json:"created"`
	DoneIn  int       `json:"done_in,omitempty" jsonschema:"the version that addressed it; absent while open"`
}

const (
	commentsMax    = 100
	commentMaxText = 1000 // runes
	videoMaxSec    = 24 * 60 * 60
)

var commentID = regexp.MustCompile(`^[0-9a-f]{8}$`)

var (
	errTooManyComments = fmt.Errorf("%d comments at most: delete some first", commentsMax)
	errCommentText     = fmt.Errorf("a comment is empty or over %d characters", commentMaxText)
)

// checkComments: the same limits for writing them here and for a backup that brings them.
func checkComments(m *Meta) error {
	if len(m.Comments) > commentsMax {
		return errTooManyComments
	}
	top := max(m.Version, m.LastVersion)
	ids := map[string]bool{}
	for _, c := range m.Comments {
		switch {
		case !commentID.MatchString(c.ID) || ids[c.ID]:
			return fmt.Errorf("comment id %q is malformed or repeated", c.ID)
		case strings.TrimSpace(c.Text) == "" || !utf8.ValidString(c.Text) || utf8.RuneCountInString(c.Text) > commentMaxText:
			return errCommentText
		case c.Version < 1 || c.Version > top || c.DoneIn < 0 || c.DoneIn > top:
			return errors.New("a comment names a version that never was")
		case c.At != nil && (*c.At < 0 || *c.At > videoMaxSec):
			return errors.New("a comment's time is out of range")
		case len(c.By) > 256:
			return errors.New("a comment's author is too long")
		}
		ids[c.ID] = true
	}
	return nil
}

// openComments are the comments no version has addressed yet.
func openComments(m *Meta) []Comment {
	var out []Comment
	for _, c := range m.Comments {
		if c.DoneIn == 0 {
			out = append(out, c)
		}
	}
	return out
}

// reconcileDone keeps comments addressed only by versions that exist: what a gone version (deleted, or left
// out of a backup) addressed is in the next one, made from it; or the comment is open again.
func reconcileDone(m *Meta) {
	for i, c := range m.Comments {
		if c.DoneIn == 0 || slices.ContainsFunc(m.Versions, func(x VersionInfo) bool { return x.Version == c.DoneIn }) {
			continue
		}
		next := slices.IndexFunc(m.Versions, func(x VersionInfo) bool { return x.Version > c.DoneIn })
		m.Comments[i].DoneIn = 0
		if next >= 0 {
			m.Comments[i].DoneIn = m.Versions[next].Version
		}
	}
}

// change reads, changes and writes an artifact's meta under the store lock (the one every meta write takes).
// It doesn't touch Updated: the list is ordered by new versions, not by edits or comments.
func (s *Store) change(id string, f func(*Meta) error) (*Meta, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	m, err := s.get(id)
	if err != nil {
		return nil, err
	}
	if err := f(m); err != nil {
		return nil, err
	}
	if err := checkMeta(m); err != nil {
		return nil, err
	}
	return m, s.writeMeta(id, m)
}

// AddComment adds a comment on version v; at (seconds) is kept only when that version is a video.
func (s *Store) AddComment(id string, v int, at *float64, text, by string) (*Meta, error) {
	text = strings.TrimSpace(text)
	return s.change(id, func(m *Meta) error {
		ver, ok := m.At(v)
		if v < 1 || !ok {
			return errNotFound
		}
		if videoDemux(ver.Entry) == "" {
			at = nil
		}
		c := Comment{Version: v, At: at, Text: text, By: by, Created: time.Now().UTC()}
		for c.ID == "" || slices.ContainsFunc(m.Comments, func(x Comment) bool { return x.ID == c.ID }) {
			b := make([]byte, 4)
			rand.Read(b)
			c.ID = hex.EncodeToString(b)
		}
		m.Comments = append(m.Comments, c)
		return nil
	})
}

// SetCommentDone marks a comment addressed (by the latest version) or open again.
func (s *Store) SetCommentDone(id, cid string, done bool) (*Meta, error) {
	return s.change(id, func(m *Meta) error {
		for i := range m.Comments {
			if m.Comments[i].ID == cid {
				m.Comments[i].DoneIn = 0
				if done {
					m.Comments[i].DoneIn = m.Version
				}
				return nil
			}
		}
		return errNotFound
	})
}

func (s *Store) DeleteComment(id, cid string) (*Meta, error) {
	return s.change(id, func(m *Meta) error {
		for i, c := range m.Comments {
			if c.ID == cid {
				m.Comments = slices.Delete(m.Comments, i, i+1)
				return nil
			}
		}
		return errNotFound
	})
}

// resolved splits ids into those m's latest version addressed and the rest (unknown, done before, or not the owner's call).
func resolved(m *Meta, ids []string) (done, not []string) {
	for _, id := range ids {
		if slices.ContainsFunc(m.Comments, func(c Comment) bool { return c.ID == id && c.DoneIn == m.Version }) {
			done = append(done, id)
		} else {
			not = append(not, id)
		}
	}
	return done, not
}

// resolve marks the open comments among ids as addressed by m's latest version; the caller holds the lock.
func resolve(m *Meta, ids []string) {
	for i := range m.Comments {
		if m.Comments[i].DoneIn == 0 && slices.Contains(ids, m.Comments[i].ID) {
			m.Comments[i].DoneIn = m.Version
		}
	}
}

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
		m, err := a.store.AddComment(r.PathValue("id"), in.Version, in.At, in.Text, a.whoami(r))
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
		m, err := a.store.SetCommentDone(r.PathValue("id"), r.PathValue("cid"), *in.Done)
		if err != nil {
			a.httpErr(w, r, err)
			return
		}
		writeJSON(w, a.describe(r, m))
	})))
	mux.HandleFunc("DELETE /api/artifacts/{id}/comments/{cid}", uiOnly(a.ownerOnly(func(w http.ResponseWriter, r *http.Request) {
		m, err := a.store.DeleteComment(r.PathValue("id"), r.PathValue("cid"))
		if err != nil {
			a.httpErr(w, r, err)
			return
		}
		writeJSON(w, a.describe(r, m))
	})))
}
