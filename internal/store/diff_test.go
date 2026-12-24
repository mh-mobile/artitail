package store

import (
	"context"
	"errors"
	"io"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// A version against the one before it in its history (v2 deleted: v3 with v1): a file sent the same is the
// same, a kept one too, one renamed by case is changed (was), and the first version has nothing to compare with.
func TestDiff(t *testing.T) {
	s := newTestStore(t)
	big := strings.Repeat("s", 100<<10)
	m := publish(t, s, "", map[string]string{"index.html": "1", "deck.html": "d", "same.txt": big, "gone.txt": "g", "kept.js": "k"})
	publish(t, s, m.ID, map[string]string{"index.html": "x"})
	_, err := s.Publish(&Meta{ID: m.ID, KeepFiles: true, CreatedBy: "x"}, func(put func(string, io.Reader) error) error {
		for n, c := range map[string]string{"index.html": "2", "Deck.html": "d", "same.txt": big, "new.md": "n"} {
			put(n, strings.NewReader(c))
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.DeleteVersion(m.ID, 2); err != nil {
		t.Fatal(err)
	}
	from, files, err := s.Diff(t.Context(), m.ID, 3)
	got := []string{}
	for _, f := range files {
		got = append(got, f.Name+":"+f.Status+":"+f.Was)
	}
	slices.Sort(got)
	want := []string{"Deck.html:changed:deck.html", "gone.txt:removed:", "index.html:changed:", "kept.js:removed:", "new.md:added:", "same.txt:same:"}
	if err != nil || from != 1 || !slices.Equal(got, want) {
		t.Errorf("%v v%d %v", err, from, got)
	}
	if _, _, err := s.Diff(t.Context(), m.ID, 1); !errors.Is(err, ErrNotFound) {
		t.Errorf("v1: %v", err)
	}
}

// A file kept into the next version is the same, without reading it.
func TestDiffKept(t *testing.T) {
	s := newTestStore(t)
	m := publish(t, s, "", map[string]string{"index.html": "1", "kept.js": "k"})
	s.Publish(&Meta{ID: m.ID, KeepFiles: true, CreatedBy: "x"}, func(put func(string, io.Reader) error) error {
		return put("index.html", strings.NewReader("2"))
	})
	_, files, _ := s.Diff(t.Context(), m.ID, 2)
	if len(files) != 2 || files[0].Status != "changed" || files[1].Status != "same" {
		t.Errorf("%+v", files)
	}
}

// Not read on for one who left: two copies of a video are GB
func TestDiffStops(t *testing.T) {
	s := newTestStore(t)
	m := publish(t, s, "", map[string]string{"a.bin": "same"})
	publish(t, s, m.ID, map[string]string{"a.bin": "same"})
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, files, err := s.Diff(ctx, m.ID, 2); !errors.Is(err, context.Canceled) || files != nil {
		t.Errorf("%v %v", files, err)
	}
	p := filepath.Join(s.dir, m.ID, "v1", "a.bin")
	if !sameFile(t.Context(), p, filepath.Join(s.dir, m.ID, "v2", "a.bin")) || sameFile(ctx, p, filepath.Join(s.dir, m.ID, "v2", "a.bin")) {
		t.Error("read with no one there, or not with one")
	}
}
