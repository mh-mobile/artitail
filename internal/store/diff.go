package store

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
)

// FileDiff is a file of a version against the version before it: added, removed, changed or same. Was: its
// name there, when the disk's folding made it the same file under another spelling (deck.html to Deck.html).
type FileDiff struct {
	Name   string `json:"name"`
	Was    string `json:"was,omitempty"`
	Status string `json:"status"`
	// Of a changed one, the bytes now and before (the page compares lines of small ones only)
	Size    int64 `json:"size,omitempty"`
	WasSize int64 `json:"was_size,omitempty"`
}

// Diff compares version v of artifact id with the version before it in its history (numbers skip deleted
// ones): from is that one's number. ErrNotFound: no such version, or it is the first. Files of one size are read
// to compare them, a video's GB too: not on once ctx is done (its error).
func (s *Store) Diff(ctx context.Context, id string, v int) (from int, out []FileDiff, err error) {
	m, err := s.get(id)
	if err != nil {
		return 0, nil, err
	}
	i := slices.IndexFunc(m.Versions, func(x VersionInfo) bool { return x.Version == v })
	if i < 1 {
		return 0, nil, ErrNotFound
	}
	a, b := m.Versions[i-1], m.Versions[i]
	file := func(v int, f string) string {
		return filepath.Join(s.dir, id, fmt.Sprintf("v%d", v), filepath.FromSlash(f))
	}
	old := map[string]string{}
	for _, f := range a.Files {
		old[FoldName(f)] = f
	}
	for _, f := range b.Files {
		w, ok := old[FoldName(f)]
		if !ok {
			out = append(out, FileDiff{Name: f, Status: "added"})
			continue
		}
		delete(old, FoldName(f))
		d := FileDiff{Name: f, Status: "changed"}
		if w != f {
			d.Was = w
		} else if sameFile(ctx, file(a.Version, w), file(b.Version, f)) {
			d.Status = "same"
		}
		if err := ctx.Err(); err != nil {
			return 0, nil, err
		}
		if d.Status == "changed" {
			d.Size, d.WasSize = size(file(b.Version, f)), size(file(a.Version, w))
		}
		out = append(out, d)
	}
	for _, f := range a.Files {
		if _, ok := old[FoldName(f)]; ok {
			out = append(out, FileDiff{Name: f, Status: "removed"})
		}
	}
	return a.Version, out, nil
}

func size(p string) int64 {
	if fi, err := os.Stat(p); err == nil {
		return fi.Size()
	}
	return 0
}

// sameFile: p and q hold the same bytes; at once for a file kept from the last version (one file, linked).
func sameFile(ctx context.Context, p, q string) bool {
	a, err := os.Open(p)
	if err != nil {
		return false
	}
	defer a.Close()
	b, err := os.Open(q)
	if err != nil {
		return false
	}
	defer b.Close()
	ai, err1 := a.Stat()
	bi, err2 := b.Stat()
	if err1 != nil || err2 != nil || ai.Size() != bi.Size() {
		return false
	}
	if os.SameFile(ai, bi) {
		return true
	}
	x, y := make([]byte, 64<<10), make([]byte, 64<<10)
	for ctx.Err() == nil {
		n, err := io.ReadFull(a, x)
		if _, err2 := io.ReadFull(b, y[:n]); err2 != nil && n > 0 {
			return false
		}
		if !bytes.Equal(x[:n], y[:n]) {
			return false
		}
		if err != nil { // io.EOF or ErrUnexpectedEOF: the end (same size)
			return err == io.EOF || err == io.ErrUnexpectedEOF
		}
	}
	return false
}
