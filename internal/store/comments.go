package store

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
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
	Node    string    `json:"node,omitempty" jsonschema:"the id of the board node it's about (in that version's .canvas)"`
	Edge    string    `json:"edge,omitempty" jsonschema:"the id of the board edge it's about (in that version's .canvas)"`
	Text    string    `json:"text"`
	By      string    `json:"by"`
	Created time.Time `json:"created"`
	DoneIn  int       `json:"done_in,omitempty" jsonschema:"the version that addressed it; absent while open"`
}

const (
	CommentsMax    = 100
	CommentMaxText = 1000 // runes
	commentMaxOn   = 256  // bytes of a node's or edge's id
	videoMaxSec    = 24 * 60 * 60
)

var commentID = regexp.MustCompile(`^[0-9a-f]{8}$`)

var (
	ErrTooManyComments = fmt.Errorf("%d comments at most: delete some first", CommentsMax)
	ErrCommentText     = fmt.Errorf("a comment is empty or over %d characters", CommentMaxText)
)

// checkComments: the same limits for writing them here and for a backup that brings them.
func checkComments(m *Meta) error {
	if len(m.Comments) > CommentsMax {
		return ErrTooManyComments
	}
	top := max(m.Version, m.LastVersion)
	ids := map[string]bool{}
	for _, c := range m.Comments {
		switch {
		case !commentID.MatchString(c.ID) || ids[c.ID]:
			return fmt.Errorf("comment id %q is malformed or repeated", c.ID)
		case strings.TrimSpace(c.Text) == "" || !utf8.ValidString(c.Text) || utf8.RuneCountInString(c.Text) > CommentMaxText:
			return ErrCommentText
		case c.Version < 1 || c.Version > top || c.DoneIn < 0 || c.DoneIn > top:
			return errors.New("a comment names a version that never was")
		case c.At != nil && (*c.At < 0 || *c.At > videoMaxSec):
			return errors.New("a comment's time is out of range")
		case len(c.By) > 256:
			return errors.New("a comment's author is too long")
		case c.Node != "" && c.Edge != "" || len(c.Node) > commentMaxOn || len(c.Edge) > commentMaxOn || !utf8.ValidString(c.Node+c.Edge):
			return Words{"コメントが指せるのは、ボードのノードか線のどちらか一つです（id は 256 バイトまで）", "a comment is about one board node or one edge (an id of 256 bytes at most)"}
		}
		ids[c.ID] = true
	}
	return nil
}

// OpenComments are the comments no version has addressed yet.
func OpenComments(m *Meta) []Comment {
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

var ErrStaleDone = Words{"新しい版が出ていたので、完了にしていません", "A newer version was published meanwhile: not marked done"}

// SetDone marks an artifact done (off the owner's list) or not. latest is the newest version the person saw: one
// published since would be marked done unseen (ErrBehind). Updated stays: the list's order is by new versions.
func (s *Store) SetDone(id string, latest int, done bool) (*Meta, error) {
	return s.change(id, func(m *Meta) error {
		if done && latest != m.Version {
			return ErrStaleDone
		}
		m.Done = done
		return nil
	})
}

// SetSeen says the owner saw version v. Only v the latest, and unread, is written: opening an artifact again
// writes nothing, and a word about a version since replaced (a newer one, or one deleted) leaves the latest unread.
func (s *Store) SetSeen(id string, v int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	m, err := s.get(id)
	if err != nil || !m.Unread() || v != m.Version {
		return err
	}
	m.Unseen = 0
	return s.writeMeta(id, m)
}

// SetUnread puts the latest version back as unseen, as the owner asked (read already, else nothing is written)
func (s *Store) SetUnread(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	m, err := s.get(id)
	if err != nil || m.Unread() {
		return err
	}
	m.Unseen = m.Version
	return s.writeMeta(id, m)
}

// Spot is where in a version a comment is about: a moment of a video, or a node or an edge of a board.
type Spot struct {
	At         *float64
	Node, Edge string
}

// AddComment adds a comment on version v; at (seconds) is kept only when that version is a video, a node or an
// edge only when it is a board. ponytail: the id isn't looked for in the board (a 2 MB parse in the lock): the
// agent reads that version's board and finds it, or not.
func (s *Store) AddComment(id string, v int, on Spot, text, by string) (*Meta, error) {
	text = strings.TrimSpace(text)
	return s.change(id, func(m *Meta) error {
		ver, ok := m.At(v)
		if v < 1 || !ok {
			return ErrNotFound
		}
		if VideoDemux(ver.Entry) == "" {
			on.At = nil
		}
		if !IsBoard(ver.Entry) {
			on.Node, on.Edge = "", ""
		}
		c := Comment{Version: v, At: on.At, Node: on.Node, Edge: on.Edge, Text: text, By: by, Created: time.Now().UTC()}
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
		return ErrNotFound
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
		return ErrNotFound
	})
}

// Resolved splits ids into those m's latest version addressed and the rest (unknown, done before, or not the owner's call).
func Resolved(m *Meta, ids []string) (done, not []string) {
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
