package store

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A publish sent again with its request id gets the first one's result: no second version, the artifact as it
// is now with the version it made (Made), only for the same device; with another artifact's id it's refused. Once
// its version is deleted, the page's or the app's (Seen) is told it's gone, an agent's publishes again. All of it
// after a restart too (a new Store on the same folder), and the ids aren't kept as sent.
func TestRequestIDReplays(t *testing.T) {
	s := newTestStore(t)
	sent := 0
	pub := func(id, req, node string, seen bool) (*Meta, error) {
		return s.Publish(&Meta{ID: id, RequestID: req, Creator: node, CreatedBy: "x", Seen: seen}, func(put func(string, io.Reader) error) error {
			sent++
			return put("index.html", strings.NewReader("x"))
		})
	}
	restart := func() {
		var err error
		if s, err = NewStore(s.Dir()); err != nil {
			t.Fatal(err)
		}
	}
	a, _ := pub("", "r1", "n1", false)
	if b, err := pub("", "r1", "n1", false); err != nil || b.ID != a.ID || b.Made != 1 || sent != 1 {
		t.Fatalf("new artifact again: %v %+v, sent %d", err, b, sent)
	}
	if b, _ := pub("", "r1", "n2", false); b.ID == a.ID { // another device's r1 is its own
		t.Errorf("another device's request replayed")
	}
	pub(a.ID, "r2", "n1", false)
	pub(a.ID, "", "n1", false) // v3
	restart()
	if b, err := pub(a.ID, "r2", "n1", false); err != nil || b.Made != 2 || b.Version != 3 || len(b.Versions) != 3 || sent != 4 {
		t.Errorf("v2 again: %v made v%d, v%d of %d, sent %d", err, b.Made, b.Version, len(b.Versions), sent)
	} else if m, _ := s.Get(a.ID); m.Version != 3 {
		t.Errorf("published again: v%d", m.Version)
	}
	if _, err := pub("", "r2", "n1", false); !errors.Is(err, ErrRequestReused) {
		t.Errorf("r2 for a new artifact: %v", err)
	}
	if b, _ := os.ReadFile(filepath.Join(s.Dir(), a.ID, "meta.json")); strings.Contains(string(b), `"r2"`) || !strings.Contains(string(b), reqKey("n1", "r2")) {
		t.Errorf("meta.json: %s", b)
	}
	if _, err := s.DeleteVersion(a.ID, 2); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if _, err := pub(a.ID, "r2", "n1", true); !errors.Is(err, ErrGone) {
			t.Errorf("v2 deleted, again from the page: %v", err)
		}
		restart()
	}
	if b, err := pub(a.ID, "r2", "n1", false); err != nil || b.Made != 4 {
		t.Errorf("v2 deleted, again from an agent: %v %+v", err, b)
	}
	restart()
	if b, err := pub(a.ID, "r2", "n1", true); err != nil || b.Made != 4 || sent != 6 {
		t.Errorf("and again: %v %+v, sent %d", err, b, sent)
	}
	// In the trash: gone (after a restart too); put back, the first one's result again
	if err := s.Delete(a.ID, 4); err != nil {
		t.Fatal(err)
	}
	restart()
	if _, err := pub("", "r1", "n1", true); !errors.Is(err, ErrGone) {
		t.Errorf("in the trash, again: %v", err)
	}
	trash, _ := s.Trash()
	if _, err := s.Restore(trash[0].Key); err != nil {
		t.Fatal(err)
	}
	if b, err := pub("", "r1", "n1", true); err != nil || b.ID != a.ID || b.Made != 1 || b.Version != 4 {
		t.Errorf("put back, again: %v %+v", err, b)
	}
}

// A replay is answered only to a device that may still see the artifact: one tagged a bot since, sending again
// what it published on another's artifact, isn't told of it (its comments since), as a publish wouldn't tell it.
func TestRequestIDReplayAskedAgainAsBot(t *testing.T) {
	s := newTestStore(t)
	pub := func(id, req, node string, bot bool) (*Meta, error) {
		return s.Publish(&Meta{ID: id, RequestID: req, Creator: node, Bot: bot, CreatedBy: "x"}, func(put func(string, io.Reader) error) error {
			return put("index.html", strings.NewReader("x"))
		})
	}
	a, _ := pub("", "", "n2", false)
	if _, err := pub(a.ID, "r1", "n1", false); err != nil {
		t.Fatal(err)
	}
	if _, err := pub(a.ID, "r1", "n1", true); !errors.Is(err, ErrNotYours) {
		t.Errorf("a bot now, sent again: %v", err)
	}
	if b, err := pub(a.ID, "r1", "n1", false); err != nil || b.Version != 2 {
		t.Errorf("a person, sent again: %v %+v", err, b)
	}
}

// The same request sent twice at once: both pass the check before the files are read. The one whose add fails
// (a patch_artifact retry finds its edits already made in the version the first published) gets the first's
// answer, not its own error.
func TestRequestIDReplaysAfterAddFails(t *testing.T) {
	s := newTestStore(t)
	m, _ := s.Publish(&Meta{Creator: "n1", CreatedBy: "x"}, func(put func(string, io.Reader) error) error {
		return put("index.html", strings.NewReader("x"))
	})
	inA, inB, done := make(chan bool), make(chan bool), make(chan *Meta)
	go func() {
		a, _ := s.Publish(&Meta{ID: m.ID, RequestID: "r", Creator: "n1"}, func(put func(string, io.Reader) error) error {
			inA <- true
			<-inA
			return put("index.html", strings.NewReader("y"))
		})
		done <- a
	}()
	<-inA
	go func() {
		<-inB // B is past its first check; A publishes
		inA <- true
		<-done
		inB <- true
	}()
	b, err := s.Publish(&Meta{ID: m.ID, RequestID: "r", Creator: "n1"}, func(put func(string, io.Reader) error) error {
		inB <- true
		<-inB
		return errors.New("old not found")
	})
	if err != nil || b.Version != 2 {
		t.Errorf("the second: %v %+v", err, b)
	}
}

// Opening an artifact again writes nothing: only an unread latest is written, once.
func TestSetSeenWritesOnce(t *testing.T) {
	s := newTestStore(t)
	m, _ := s.Publish(&Meta{Creator: "n1", CreatedBy: "x"}, func(put func(string, io.Reader) error) error {
		return put("index.html", strings.NewReader("x"))
	})
	if !m.Unread() {
		t.Fatal("not unread")
	}
	meta := filepath.Join(s.Dir(), m.ID, "meta.json")
	os.Chtimes(meta, time.Time{}, time.Unix(1, 0))
	if s.SetSeen(m.ID, 2); stamp(t, meta) != 1 {
		t.Error("written for a version it hasn't")
	}
	if s.SetSeen(m.ID, 1); stamp(t, meta) == 1 {
		t.Error("not written")
	}
	os.Chtimes(meta, time.Time{}, time.Unix(1, 0))
	if s.SetSeen(m.ID, 1); stamp(t, meta) != 1 {
		t.Error("written again")
	}
	if m, _ := s.Get(m.ID); m.Unread() {
		t.Error("still unread")
	}
}

func stamp(t *testing.T, p string) int64 {
	st, err := os.Stat(p)
	if err != nil {
		t.Fatal(err)
	}
	return st.ModTime().Unix()
}

// v0106File is meta.json as v0.106 read it (metaFile at 110bff6; Meta's JSON is the same since): json.Unmarshal,
// which skips a field it doesn't know.
type v0106File struct {
	*Meta
	Creator    string `json:"creator_node,omitempty"`
	CreatorBot bool   `json:"creator_bot,omitempty"`
	Unseen     int    `json:"unseen,omitempty"`
}

// Rolled back to v0.106, a meta.json written now reads as it was: the request ids are its only new field, and
// only meta.json has them (not a backup, nor Meta as the API and MCP send it). Written by v0.106 again, it reads
// here, its ids gone.
func TestMetaRollsBack(t *testing.T) {
	s := newTestStore(t)
	m, err := s.Publish(&Meta{RequestID: "r1", RequestSum: "s", Creator: "n1", CreatedBy: "x"}, func(put func(string, io.Reader) error) error {
		return put("index.html", strings.NewReader("x"))
	})
	if err != nil {
		t.Fatal(err)
	}
	if m, err = s.AddComment(m.ID, "", 1, Spot{}, "c", "me"); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(filepath.Join(s.Dir(), m.ID, "meta.json"))
	var old Meta
	f := v0106File{Meta: &old}
	if err := json.Unmarshal(b, &f); err != nil || old.ID != m.ID || len(old.Versions) != 1 || len(old.Comments) != 1 || f.Creator != "n1" || f.Unseen != 1 {
		t.Fatalf("v0.106 reads %v %+v %+v", err, old, f)
	}
	var keys, known map[string]any
	json.Unmarshal(b, &keys)
	k, _ := json.Marshal(f)
	json.Unmarshal(k, &known)
	for key := range keys {
		if _, ok := known[key]; !ok && key != "requests" {
			t.Errorf("v0.106 doesn't know %q", key)
		}
	}
	var zip bytes.Buffer
	if _, err := s.Export(&zip); err != nil {
		t.Fatal(err)
	}
	api, _ := json.Marshal(m)
	for _, out := range []string{zip.String(), string(api)} {
		if strings.Contains(out, reqKey("n1", "r1")) || strings.Contains(out, `"requests"`) {
			t.Error("the request id is sent")
		}
	}
	if err := os.WriteFile(filepath.Join(s.Dir(), m.ID, "meta.json"), k, 0o600); err != nil { // v0.106 writes it again
		t.Fatal(err)
	}
	s, _ = NewStore(s.Dir())
	if m, err := s.Get(m.ID); err != nil || len(m.Comments) != 1 || m.Creator != "n1" || len(m.requests) != 0 {
		t.Errorf("read back: %v %+v", err, m)
	}
}

// A key whose version was deleted, sent again by an agent, made another artifact: after a restart its retry gets
// that one, whichever folder is read first (ids are random: tried a few times).
func TestRequestIDRepublishedElsewhere(t *testing.T) {
	for range 8 {
		s := newTestStore(t)
		pub := func(id string) *Meta {
			m, err := s.Publish(&Meta{ID: id, RequestID: map[bool]string{true: "r1"}[id == ""], Creator: "n1", CreatedBy: "x"}, func(put func(string, io.Reader) error) error {
				return put("index.html", strings.NewReader("x"))
			})
			if err != nil {
				t.Fatal(err)
			}
			return m
		}
		a := pub("")
		pub(a.ID)
		if _, err := s.DeleteVersion(a.ID, 1); err != nil {
			t.Fatal(err)
		}
		b := pub("") // r1 again: its v1 gone, published again
		s, _ = NewStore(s.Dir())
		if c := pub(""); b.ID == a.ID || c.ID != b.ID {
			t.Fatalf("a %s, b %s, then %s", a.ID, b.ID, c.ID)
		}
	}
}
