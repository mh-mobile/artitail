package store

import (
	"errors"
	"fmt"
	"io"
	"runtime"
	"strings"
	"testing"
)

// A board is read on every request: what is refused costs little, and the largest one drawn is read in a few MB.
func TestParseBoardCost(t *testing.T) {
	alloc := func(b []byte) uint64 { // the bytes read from the file aren't counted
		runtime.GC()
		var m0, m1 runtime.MemStats
		runtime.ReadMemStats(&m0)
		ParseBoard(b)
		runtime.ReadMemStats(&m1)
		return m1.TotalAlloc - m0.TotalAlloc
	}
	var empty, keys, big strings.Builder
	empty.WriteString(`{"nodes":[`) // 2 MB of {}: refused at the 2,001st
	for empty.Len() < BoardMax-10 {
		empty.WriteString(`{},`)
	}
	empty.WriteString(`{}]}`)
	keys.WriteString(`{"nodes":[{"id":"a","x":0,"y":0,"width":1,"height":1`) // a node with 2 MB of keys
	for i := 0; keys.Len() < BoardMax-20; i++ {
		fmt.Fprintf(&keys, `,"%x":0`, i)
	}
	keys.WriteString(`}]}`)
	big.WriteString(`{"nodes":[`) // the largest drawn: 2,000 notes of 250 characters, 4,000 edges
	for i := range 2000 {
		fmt.Fprintf(&big, `%s{"id":"n%d","type":"text","x":%d,"y":%d,"width":200,"height":100,"text":"%s"}`, map[bool]string{true: ",", false: ""}[i > 0], i, i%50*250, i/50*150, strings.Repeat("あ", 250))
	}
	big.WriteString(`],"edges":[`)
	for i := range 4000 {
		fmt.Fprintf(&big, `%s{"id":"e%d","fromNode":"n%d","toNode":"n%d"}`, map[bool]string{true: ",", false: ""}[i > 0], i, i%2000, (i*7+1)%2000)
	}
	big.WriteString(`]}`)
	if _, err := ParseBoard([]byte(big.String())); err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		b   string
		max uint64
	}{"2 MB of {}": {empty.String(), 1 << 20}, "a node's 2 MB of keys": {keys.String(), 1 << 20}, "the largest drawn": {big.String(), 24 << 20}} {
		a := alloc([]byte(c.b))
		if a > c.max {
			t.Errorf("%s (%d bytes): %d KB read, %d KB at most", name, len(c.b), a>>10, c.max>>10)
		}
	}
}

// A board's handwriting (a PNG the app saved beside it) isn't lost to an agent sending the board alone: that
// version is refused, and one that keeps the files, sends the image again or no longer shows it lands. A file the
// last version didn't have may be shown (a vault's), and a group's background counts as a file node does.
func TestBoardKeepsWhatItShows(t *testing.T) {
	s, err := NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	board := func(nodes ...string) string {
		var ns []string
		for i, n := range nodes {
			ns = append(ns, fmt.Sprintf(`{"id":"n%d","x":0,"y":0,"width":10,"height":10,%s}`, i, n))
		}
		return `{"nodes":[` + strings.Join(ns, ",") + `]}`
	}
	ink, bg := `"type":"file","file":"handwriting/a.png"`, `"type":"group","background":"Bg.png"`
	pub := func(id string, keep bool, files map[string]string) (*Meta, error) {
		return s.Publish(&Meta{ID: id, Title: "t", Entry: "b.canvas", KeepFiles: keep}, func(put func(string, io.Reader) error) error {
			for name, body := range files {
				if err := put(name, strings.NewReader(body)); err != nil {
					return err
				}
			}
			return nil
		})
	}
	m, err := pub("", false, map[string]string{"b.canvas": board(ink, bg), "handwriting/a.png": "png", "bg.png": "png"})
	if err != nil {
		t.Fatal(err)
	}
	var w Words
	for _, sent := range []map[string]string{
		{"b.canvas": board(ink, bg)},                // both dropped
		{"b.canvas": board(ink), "bg.png": "png"},   // the handwriting dropped
		{"b.canvas": board(ink, bg), "BG.PNG": "x"}, // the background sent again, in another case; the handwriting dropped
	} {
		if _, err := pub(m.ID, false, sent); !errors.As(err, &w) || !strings.Contains(w.Ja, "handwriting/a.png") && !strings.Contains(w.Ja, "bg.png") {
			t.Errorf("%v: %v, want refused", sent, err)
		}
	}
	for i, ok := range []struct {
		keep bool
		sent map[string]string
	}{
		{true, map[string]string{"b.canvas": board(ink, bg)}},                                                  // kept
		{false, map[string]string{"b.canvas": board(ink, bg), "handwriting/a.png": "png", "bg.png": "p"}},      // sent again
		{false, map[string]string{"b.canvas": board(`"type":"file","file":"vault/x.png"`, bg), "bg.png": "p"}}, // not shown; another never there
		{false, map[string]string{"b.canvas": board(), "index.html": "x"}},                                     // none shown
	} {
		if _, err := pub(m.ID, ok.keep, ok.sent); err != nil {
			t.Errorf("%d: %v", i, err)
		}
	}
}
