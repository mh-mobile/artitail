package store

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"image/jpeg"
	"io/fs"
	"log"
	"os"
	"path/filepath"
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
	At      *float64  `json:"at,omitempty" jsonschema:"seconds into the video or sound it's about"`
	Node    string    `json:"node,omitempty" jsonschema:"the id of the board node it's about (in that version's .canvas)"`
	Edge    string    `json:"edge,omitempty" jsonschema:"the id of the board edge it's about (in that version's .canvas)"`
	Text    string    `json:"text"`
	Images  int       `json:"images,omitempty" jsonschema:"how many pictures the owner attached to it (screenshots, say); its text may be empty then"`
	By      string    `json:"by"`
	Created time.Time `json:"created"`
	DoneIn  int       `json:"done_in,omitempty" jsonschema:"the version that addressed it (with by_hand: the latest as it was marked done); absent while open"`
	ByHand  bool      `json:"by_hand,omitempty" jsonschema:"the owner marked it done themselves, not a version that addressed it"`
}

const (
	CommentsMax    = 100
	CommentMaxText = 1000 // runes
	commentMaxOn   = 256  // bytes of a node's or edge's id
	videoMaxSec    = 24 * 60 * 60

	CommentMaxImages    = 4
	CommentImageMax     = 3 << 19 // 1.5 MB each: the page and the app make them 1600 px JPEGs, under 1 MB
	commentImageMaxSide = 4096
)

// A comment's pictures are <id>/comments/<comment id>-<1…>.jpg: beside the versions, so nothing that serves, shares
// or zips a version's files finds them. Comment.Images says how many there are.
const commentDir = "comments"

func commentImageName(cid string, n int) string { return fmt.Sprintf("%s-%d.jpg", cid, n) }

var commentID = regexp.MustCompile(`^[0-9a-f]{8}$`)

var (
	ErrTooManyComments = fmt.Errorf("%d comments at most: delete some first", CommentsMax)
	ErrCommentImage    = Words{
		fmt.Sprintf("コメントに付けられる画像は、JPEG で %d 枚までです（1 枚 1.5 MB、縦横 %d px まで）", CommentMaxImages, commentImageMaxSide),
		fmt.Sprintf("a comment takes %d JPEG pictures at most (1.5 MB and %d px a side each)", CommentMaxImages, commentImageMaxSide)}
	ErrCommentText = fmt.Errorf("a comment is empty or over %d characters", CommentMaxText)
	ErrCommentID   = Words{"この id のコメントは、別の内容でもうあります。新しい id で送ってください", "A comment with this id, and other contents, is there already: send it with a new id"}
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
		case c.Images < 0 || c.Images > CommentMaxImages:
			return ErrCommentImage
		case strings.TrimSpace(c.Text) == "" && c.Images == 0 || !utf8.ValidString(c.Text) || utf8.RuneCountInString(c.Text) > CommentMaxText:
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
// out of a backup) addressed is in the next one, made from it; or the comment is open again. One the owner marked done
// stays so: at the next one, or the latest left.
func reconcileDone(m *Meta) {
	for i, c := range m.Comments {
		if c.DoneIn == 0 || slices.ContainsFunc(m.Versions, func(x VersionInfo) bool { return x.Version == c.DoneIn }) {
			continue
		}
		next := slices.IndexFunc(m.Versions, func(x VersionInfo) bool { return x.Version > c.DoneIn })
		m.Comments[i].DoneIn = 0
		if next < 0 && c.ByHand {
			next = len(m.Versions) - 1
		}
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

var ErrStaleDone = Words{"最新の版が変わっていたので（新しい版が出たか、削除されました）、完了にしていません", "The latest version has changed (one was published or deleted meanwhile): not marked done"}

// SetDone marks an artifact done (off the owner's list) or not. latest is the newest version the person saw: one
// published since would be marked done unseen (ErrBehind). Updated stays: the list's order is by new versions.
func (s *Store) SetDone(id string, latest int, done bool) (*Meta, error) {
	return s.change(id, func(m *Meta) error {
		if done && latest != m.Version {
			return ErrStaleDone
		}
		m.Done = done
		m.Kept = m.Kept && !done // in one place; "not done", of one kept, leaves it there
		return nil
	})
}

// SetKept puts an artifact among those the owner comes back to (Meta.Kept), or takes it out, back on their list. No
// latest to name, as SetDone has: a version not seen yet is unread there too.
func (s *Store) SetKept(id string, kept bool) (*Meta, error) {
	return s.change(id, func(m *Meta) error {
		m.Kept = kept
		m.Done = m.Done && !kept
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
// images: its pictures (JPEG). On the disk before the meta counts them; a comment refused leaves none.
// cid: the comment's id, chosen by the client ("": one is made). Sent again with the same comment (a retry after
// a lost answer), the artifact is answered as it is, nothing written; with another, ErrCommentID.
func (s *Store) AddComment(id, cid string, v int, on Spot, text, by string, images ...[]byte) (*Meta, error) {
	text = strings.TrimSpace(text)
	if cid != "" && !commentID.MatchString(cid) { // its pictures' file names are made of it
		return nil, errors.New("a comment's id is 8 characters of 0-9 and a-f")
	}
	if len(images) > CommentMaxImages {
		return nil, ErrCommentImage
	}
	for _, b := range images {
		if err := checkCommentImage(b); err != nil {
			return nil, err
		}
	}
	var wrote string
	var there *Meta
	m, err := s.change(id, func(m *Meta) error {
		ver, ok := m.At(v)
		if ok {
			if VideoDemux(ver.Entry) == "" && !IsAudio(ver.Entry) {
				on.At = nil
			}
			if !IsBoard(ver.Entry) {
				on.Node, on.Edge = "", ""
			}
		}
		// Before the version is looked for: it may have been deleted since the comment was made
		if i := slices.IndexFunc(m.Comments, func(c Comment) bool { return c.ID == cid }); cid != "" && i >= 0 {
			c := m.Comments[i]
			same := c.Version == v && c.Text == text && (c.At == nil) == (on.At == nil) && (c.At == nil || *c.At == *on.At) && c.Node == on.Node && c.Edge == on.Edge && c.Images == len(images)
			for n := 0; same && n < len(images); n++ {
				b, err := os.ReadFile(filepath.Join(s.dir, id, commentDir, commentImageName(cid, n+1)))
				if err != nil { // the server's to say, not other contents: one missing is one lost
					return err
				}
				same = bytes.Equal(b, images[n])
			}
			if !same {
				return ErrCommentID
			}
			there = m
			return errThere
		}
		if v < 1 || !ok {
			return ErrNotFound
		}
		c := Comment{ID: cid, Version: v, At: on.At, Node: on.Node, Edge: on.Edge, Text: text, Images: len(images), By: by, Created: time.Now().UTC()}
		for c.ID == "" || slices.ContainsFunc(m.Comments, func(x Comment) bool { return x.ID == c.ID }) {
			b := make([]byte, 4)
			rand.Read(b)
			c.ID = hex.EncodeToString(b)
		}
		m.Comments = append(m.Comments, c)
		if len(images) == 0 {
			return nil
		}
		if free, ok := FreeSpace(s.dir); ok && free < DiskSpare {
			return ErrDiskFull
		}
		// Under the lock, the artifact there: a folder made for one just deleted would be files without a meta.json
		wrote = c.ID
		dir := filepath.Join(s.dir, id, commentDir)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return err
		}
		for i, b := range images {
			if err := WriteFileSynced(filepath.Join(dir, commentImageName(wrote, i+1)), b); err != nil {
				return err
			}
		}
		return nil
	})
	if errors.Is(err, errThere) {
		return there, nil
	}
	if err != nil && wrote != "" {
		s.removeCommentImages(id, wrote, len(images))
	}
	return m, err
}

// errThere: the comment AddComment was sent is there already (a retry)
var errThere = errors.New("there already")

// checkCommentImage: a JPEG of a sane size, as the page and the app send (they shrink it, and drop where a photo was
// taken). One kind: every agent's model reads it.
func checkCommentImage(b []byte) error {
	if len(b) > CommentImageMax {
		return ErrCommentImage
	}
	c, err := jpeg.DecodeConfig(bytes.NewReader(b))
	if err != nil || c.Width < 1 || c.Height < 1 || c.Width > commentImageMaxSide || c.Height > commentImageMaxSide {
		return ErrCommentImage
	}
	return nil
}

// CommentImage reads the nth (from 1) picture of a comment of m.
func (s *Store) CommentImage(m *Meta, cid string, n int) ([]byte, error) {
	i := slices.IndexFunc(m.Comments, func(c Comment) bool { return c.ID == cid })
	if i < 0 || n < 1 || n > m.Comments[i].Images {
		return nil, ErrNotFound
	}
	b, err := os.ReadFile(filepath.Join(s.dir, m.ID, commentDir, commentImageName(cid, n)))
	if errors.Is(err, fs.ErrNotExist) { // deleted meanwhile
		return nil, ErrNotFound
	}
	return b, err
}

// removeCommentImages: those of a comment no meta lists any more, after the write that took it out (or failed to
// put it in). Looked at again under the lock: a retry of it may have put it back with them since. One that can't be
// removed goes on the next start (sweepComments).
func (s *Store) removeCommentImages(id, cid string, n int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if m, err := s.get(id); err == nil && slices.ContainsFunc(m.Comments, func(c Comment) bool { return c.ID == cid }) || err != nil && !errors.Is(err, ErrNotFound) {
		return
	}
	for i := range n {
		if err := os.Remove(filepath.Join(s.dir, id, commentDir, commentImageName(cid, i+1))); err != nil && !errors.Is(err, fs.ErrNotExist) {
			log.Printf("comment %s/%s: %q", id, cid, err)
		}
	}
}

var commentImageFile = regexp.MustCompile(`^([0-9a-f]{8})-([1-9])\.jpg(\.tmp)?$`)

// sweepComments removes the pictures no comment of m lists (a crash between writing them and the meta, or between a
// comment's deletion and theirs), and nothing the store didn't make.
func (s *Store) sweepComments(m *Meta) {
	files, _ := os.ReadDir(filepath.Join(s.dir, m.ID, commentDir))
	for _, f := range files {
		p := commentImageFile.FindStringSubmatch(f.Name())
		if p == nil || p[3] == "" && slices.ContainsFunc(m.Comments, func(c Comment) bool { return c.ID == p[1] && int(p[2][0]-'0') <= c.Images }) {
			continue
		}
		log.Printf("start: removing %s/%s/%s (no such comment)", m.ID, commentDir, f.Name())
		os.Remove(filepath.Join(s.dir, m.ID, commentDir, f.Name()))
	}
}

// SetCommentDone marks a comment addressed (by the latest version) or open again.
func (s *Store) SetCommentDone(id, cid string, done bool) (*Meta, error) {
	return s.change(id, func(m *Meta) error {
		for i := range m.Comments {
			if m.Comments[i].ID == cid {
				if !done {
					m.Comments[i].DoneIn, m.Comments[i].ByHand = 0, false
				} else if m.Comments[i].DoneIn == 0 { // done already, by a version: that one did it still
					m.Comments[i].DoneIn, m.Comments[i].ByHand = m.Version, true
				}
				return nil
			}
		}
		return ErrNotFound
	})
}

// DeleteComment removes a comment, then its pictures.
func (s *Store) DeleteComment(id, cid string) (*Meta, error) {
	images := 0
	m, err := s.change(id, func(m *Meta) error {
		for i, c := range m.Comments {
			if c.ID == cid {
				images = c.Images
				m.Comments = slices.Delete(m.Comments, i, i+1)
				return nil
			}
		}
		return ErrNotFound
	})
	if err == nil {
		s.removeCommentImages(id, cid, images)
	}
	return m, err
}

// Resolved splits ids into those m's version v addressed and the rest (unknown, done before, or not the owner's call).
func Resolved(m *Meta, ids []string, v int) (done, not []string) {
	for _, id := range ids {
		if slices.ContainsFunc(m.Comments, func(c Comment) bool { return c.ID == id && c.DoneIn == v && !c.ByHand }) {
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
