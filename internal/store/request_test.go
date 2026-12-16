package store

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A publish sent again with its request id gets the first one's result: no second version, the version it made
// (not the latest), only for the same device; with another artifact's id it's refused; once its version is
// deleted, it publishes again.
func TestRequestIDReplays(t *testing.T) {
	s := newTestStore(t)
	sent := 0
	pub := func(id, req, node string) (*Meta, error) {
		return s.Publish(&Meta{ID: id, RequestID: req, Creator: node, CreatedBy: "x"}, func(put func(string, io.Reader) error) error {
			sent++
			return put("index.html", strings.NewReader("x"))
		})
	}
	a, _ := pub("", "r1", "n1")
	if b, err := pub("", "r1", "n1"); err != nil || b.ID != a.ID || b.Version != 1 || sent != 1 {
		t.Fatalf("new artifact again: %v %+v, sent %d", err, b, sent)
	}
	if b, _ := pub("", "r1", "n2"); b.ID == a.ID { // another device's r1 is its own
		t.Errorf("another device's request replayed")
	}
	v2, _ := pub(a.ID, "r2", "n1")
	pub(a.ID, "", "n1") // v3
	if b, err := pub(a.ID, "r2", "n1"); err != nil || b.Version != 2 || len(b.Versions) != 2 || sent != 4 {
		t.Errorf("v2 again: %v v%d of %d, sent %d", err, b.Version, len(b.Versions), sent)
	} else if m, _ := s.Get(a.ID); m.Version != 3 {
		t.Errorf("published again: v%d", m.Version)
	}
	if _, err := pub("", "r2", "n1"); !errors.Is(err, ErrRequestReused) {
		t.Errorf("r2 for a new artifact: %v", err)
	}
	if _, err := s.DeleteVersion(a.ID, v2.Version); err != nil {
		t.Fatal(err)
	}
	if b, err := pub(a.ID, "r2", "n1"); err != nil || b.Version != 4 {
		t.Errorf("v2 deleted, again: %v %+v", err, b)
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

// A replay answers as its version was: who published it, not who published the latest (a bot is shown
// created_by of its own versions only: ForBot).
func TestRequestIDReplaysItsPublisher(t *testing.T) {
	s := newTestStore(t)
	pub := func(id, req, by string) *Meta {
		m, err := s.Publish(&Meta{ID: id, RequestID: req, Creator: "n1", CreatedBy: by}, func(put func(string, io.Reader) error) error {
			return put("index.html", strings.NewReader(by))
		})
		if err != nil {
			t.Fatal(err)
		}
		return m
	}
	a := pub("", "r1", "bot")
	pub(a.ID, "", "phone")
	if b := pub("", "r1", "bot"); b.CreatedBy != "bot" || b.Version != 1 {
		t.Errorf("replayed v%d by %q", b.Version, b.CreatedBy)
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
