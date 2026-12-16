package store

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"
	"time"
)

const inkOK = `{"ink":1,"strokes":[{"id":"a1","tool":"pen","color":"ink","width":4,"points":[0,0,100,0]},{"id":"b-2_","tool":"marker","color":"5","width":18,"points":[10,10]},{"id":"c","tool":"pen","color":"#A0B1C2","width":0.5,"points":[-5,-5,5,5,9,1]}]}`

// What all three apps read the same way is let in; anything they'd read otherwise, or couldn't draw, is refused.
func TestParseInk(t *testing.T) {
	d, err := ParseInk([]byte(inkOK))
	if err != nil || len(d.Strokes) != 3 || d.Strokes[2].Points[4] != 9 {
		t.Fatalf("%+v %v", d, err)
	}
	if _, err := ParseInk([]byte(`{"ink":1,"strokes":[]}`)); err != nil { // a new whiteboard
		t.Error(err)
	}
	if _, err := ParseInk([]byte(`{"ink":1.0}` + "\n")); err != nil { // as JSON.parse reads it
		t.Error(err)
	}
	s := func(stroke string) string { return `{"ink":1,"strokes":[` + stroke + `]}` }
	good := `"tool":"pen","color":"ink","width":4,"points":[0,0]`
	for name, b := range map[string]string{
		"no version":       `{"strokes":[]}`,
		"version 2":        `{"ink":2,"strokes":[]}`,
		"a key of its own": s(`{"id":"a",` + good + `,"d":"M0 0"}`),
		"top key":          `{"ink":1,"strokes":[],"svg":"<script>"}`,
		"key twice":        s(`{"id":"a","id":"b",` + good + `}`),
		"key spelling":     s(`{"ID":"a",` + good + `}`),
		"no id":            s(`{` + good + `}`),
		"id taken":         s(`{"id":"a",` + good + `},{"id":"a",` + good + `}`),
		"id markup":        s(`{"id":"a\"><x",` + good + `}`),
		"id long":          s(`{"id":"` + strings.Repeat("a", 65) + `",` + good + `}`),
		"tool":             s(`{"id":"a","tool":"brush","color":"ink","width":4,"points":[0,0]}`),
		"color":            s(`{"id":"a","tool":"pen","color":"red","width":4,"points":[0,0]}`),
		"color css":        s(`{"id":"a","tool":"pen","color":"#fff;x","width":4,"points":[0,0]}`),
		"width 0":          s(`{"id":"a","tool":"pen","color":"ink","width":0,"points":[0,0]}`),
		"width big":        s(`{"id":"a","tool":"pen","color":"ink","width":201,"points":[0,0]}`),
		"no points":        s(`{"id":"a","tool":"pen","color":"ink","width":4,"points":[]}`),
		"odd points":       s(`{"id":"a","tool":"pen","color":"ink","width":4,"points":[0,0,1]}`),
		"far point":        s(`{"id":"a","tool":"pen","color":"ink","width":4,"points":[0,1e7]}`),
		"huge number":      s(`{"id":"a","tool":"pen","color":"ink","width":4,"points":[0,1e400]}`),
		"string point":     s(`{"id":"a","tool":"pen","color":"ink","width":4,"points":[0,"1"]}`),
		"after":            `{"ink":1,"strokes":[]} {}`,
		"after a bracket":  `{"ink":1,"strokes":[]}]`,
		"null point":       s(`{"id":"a","tool":"pen","color":"ink","width":4,"points":[0,null]}`),
		"null strokes":     `{"ink":1,"strokes":null}`,
		"not an object":    `[1]`,
		"not utf-8":        "{\"ink\":1,\"strokes\":[],\"x\":\"\xff\"}",
	} {
		var w Words
		if _, err := ParseInk([]byte(b)); !errors.As(err, &w) {
			t.Errorf("%s: %v, want refused in words", name, err)
		}
	}
	var many strings.Builder
	many.WriteString(`{"ink":1,"strokes":[`)
	for i := range inkMaxStrokes + 1 {
		fmt.Fprintf(&many, `%s{"id":"s%d",%s}`, map[bool]string{true: ",", false: ""}[i > 0], i, good)
	}
	many.WriteString(`]}`)
	if _, err := ParseInk([]byte(many.String())); err == nil || !strings.Contains(err.Error(), "strokes at most") {
		t.Errorf("too many strokes: %v", err)
	}
}

// The SVG is made of numbers and checked colors only, framed by the bounds the apps work out the same way.
func TestInkSVG(t *testing.T) {
	d, _ := ParseInk([]byte(inkOK))
	x, y, w, h := InkBounds(d)
	// marker: (10,10) ± 9; pen c: (-5,-5) ± 0.25; pen a: (100,0) ± 2; then 16 around
	if x != -5.25-16 || y != -5.25-16 || w != 102+5.25+32 || h != 19+5.25+32 {
		t.Errorf("bounds %v %v %v %v", x, y, w, h)
	}
	svg := string(InkSVG(d))
	for _, want := range []string{`viewBox="-21.25 -21.25 139.25 56.25"`, `<path d="M0.0 0.0L100.0 0.0" stroke="#1d1d1f" stroke-width="4"/>`,
		`d="M10.0 10.0l0 0" stroke="#0ea5b7" stroke-width="18" stroke-opacity="0.35"`, `d="M-5.0 -5.0Q5.0 5.0 7.0 3.0L9.0 1.0" stroke="#a0b1c2"`, `fill="#ffffff"`} {
		if !strings.Contains(svg, want) {
			t.Errorf("no %s in %s", want, svg)
		}
	}
	if strings.Contains(svg, "a1") || strings.Contains(svg, "b-2_") {
		t.Error("ids went into the SVG")
	}
	if x, y, w, h := InkBounds(&Ink{Ink: 1}); x != 0 || y != 0 || w != 1 || h != 1 {
		t.Error("empty bounds")
	}
}

// Strokes land where their points are, the marker lighter, the paper white; a drawing that would take too long is
// made smaller, not slow.
func TestInkImage(t *testing.T) {
	d, _ := ParseInk([]byte(`{"ink":1,"strokes":[{"id":"a","tool":"pen","color":"ink","width":10,"points":[0,0,200,0]},{"id":"b","tool":"marker","color":"ink","width":10,"points":[0,100,200,100]}]}`))
	img := InkImage(d, 500, false)
	b := img.Bounds()
	if b.Dx() != 500 || b.Dy() >= 500 {
		t.Fatalf("size %v", b)
	}
	// bounds: x -21..221 (242 wide), y -21..121: scale 500/242
	at := func(x, y float64) uint8 { return img.RGBAAt(int((x+21)*500/242), int((y+21)*500/242)).R }
	if pen, marker, paper := at(100, 0), at(100, 100), at(100, 50); pen > 40 || marker < 120 || marker > 200 || paper != 255 {
		t.Errorf("pen %d marker %d paper %d", pen, marker, paper)
	}
	if sq := InkImage(d, 176, true).Bounds(); sq.Dx() != 176 || sq.Dy() != 176 {
		t.Errorf("square %v", sq)
	}
	var heavy strings.Builder // 400 strokes of width 200 across a small plane: 1e10 pixel visits at full size
	heavy.WriteString(`{"ink":1,"strokes":[`)
	for i := range 400 {
		fmt.Fprintf(&heavy, `%s{"id":"s%d","tool":"pen","color":"ink","width":200,"points":[0,0,1000,1000,0,1000,1000,0]}`, map[bool]string{true: ",", false: ""}[i > 0], i)
	}
	heavy.WriteString(`]}`)
	h, err := ParseInk([]byte(heavy.String()))
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	img = InkImage(h, 4096, false)
	if d := time.Since(start); d > 10*time.Second || img.Bounds().Dx() >= 4096 {
		t.Errorf("%v at %v: not made smaller", d, img.Bounds())
	}
	// Short segments, but each stroke's box the whole plane: its coverage is made and laid on over all of it
	var long strings.Builder
	long.WriteString(`{"ink":1,"strokes":[`)
	for i := range 2000 {
		fmt.Fprintf(&long, `%s{"id":"s%d","tool":"pen","color":"ink","width":0.5,"points":[`, map[bool]string{true: ",", false: ""}[i > 0], i)
		for k := range 250 {
			fmt.Fprintf(&long, `%s%d,%d`, map[bool]string{true: ",", false: ""}[k > 0], k*4, k*4)
		}
		long.WriteString(`]}`)
	}
	long.WriteString(`]}`)
	if l, err := ParseInk([]byte(long.String())); err != nil {
		t.Fatal(err)
	} else if img := InkImage(l, 1000, false); img.Bounds().Dx() >= 1000 {
		t.Errorf("%v: the strokes' boxes not counted", img.Bounds())
	}
	// One wide stroke over a tiny place, 500000 points: as small as fits the budget, below 32 too
	var dense strings.Builder
	dense.WriteString(`{"ink":1,"strokes":[{"id":"a","tool":"pen","color":"ink","width":200,"points":[`)
	for k := range 500000 {
		fmt.Fprintf(&dense, `%s%d,0`, map[bool]string{true: ",", false: ""}[k > 0], k%2)
	}
	dense.WriteString(`]}]}`)
	if l, err := ParseInk([]byte(dense.String())); err != nil {
		t.Fatal(err)
	} else if s := 1568.0; inkWork(l, s/233, s, s) > inkRasterBudget {
		start := time.Now()
		img := InkImage(l, 1568, false)
		if w, h := float64(img.Bounds().Dx()), float64(img.Bounds().Dy()); inkWork(l, w/233, w, h) > inkRasterBudget {
			t.Errorf("%v in %v: drawn past the budget", img.Bounds(), time.Since(start))
		}
	}
}

// A board sent with keep_files doesn't carry the owner's handwriting it no longer shows (an edit writes a new
// file; a deleted one is gone); what it shows and other files are kept, and with the board kept (not sent)
// nothing of it is dropped.
func TestHandwritingNotKept(t *testing.T) {
	s := newTestStore(t)
	board := func(files ...string) string {
		var ns []string
		for i, f := range files {
			ns = append(ns, fmt.Sprintf(`{"id":"n%d","type":"file","file":%q,"x":0,"y":0,"width":10,"height":10}`, i, f))
		}
		return `{"nodes":[` + strings.Join(ns, ",") + `]}`
	}
	pub := func(id string, files map[string]string) *Meta {
		m, err := s.Publish(&Meta{ID: id, Title: "t", KeepFiles: id != ""}, func(put func(string, io.Reader) error) error {
			for name, body := range files {
				if err := put(name, strings.NewReader(body)); err != nil {
					return err
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		return m
	}
	ink := `{"ink":1,"strokes":[]}`
	m := pub("", map[string]string{"b.canvas": board("handwriting/a.ink", "handwriting/old.png"), "handwriting/a.ink": ink, "handwriting/old.png": "png", "notes.md": "x"})
	m = pub(m.ID, map[string]string{"b.canvas": board("handwriting/b.ink"), "handwriting/b.ink": ink}) // a edited into b; old deleted
	if got := strings.Join(m.Files, " "); got != "b.canvas handwriting/b.ink notes.md" {
		t.Errorf("after the edit: %s", got)
	}
	m = pub(m.ID, map[string]string{"handwriting/stray.ink": ink}) // the board kept: nothing of it dropped
	m = pub(m.ID, map[string]string{"notes.md": "y"})
	if got := strings.Join(m.Files, " "); got != "b.canvas handwriting/b.ink handwriting/stray.ink notes.md" {
		t.Errorf("with the board kept: %s", got)
	}
	if v1, _ := m.At(1); len(v1.Files) != 4 {
		t.Errorf("the first version changed: %v", v1.Files)
	}
	// Two boards, one sent: the other's handwriting is what it shows, so nothing under handwriting/ is dropped
	m = pub("", map[string]string{"b.canvas": board("handwriting/b.ink"), "c.canvas": board("handwriting/c.ink"), "handwriting/b.ink": ink, "handwriting/c.ink": ink})
	m = pub(m.ID, map[string]string{"b.canvas": board("handwriting/b.ink")})
	if got := strings.Join(m.Files, " "); got != "b.canvas c.canvas handwriting/b.ink handwriting/c.ink" {
		t.Errorf("with another board kept: %s", got)
	}
}

// A .ink the apps couldn't read is refused on publish, and a whiteboard opens before images but after a page.
func TestPublishInk(t *testing.T) {
	s := newTestStore(t)
	_, err := s.Publish(&Meta{Title: "t"}, func(put func(string, io.Reader) error) error {
		return put("w.ink", strings.NewReader(`{"ink":1,"strokes":[{"id":"a"}]}`))
	})
	var w Words
	if !errors.As(err, &w) || !strings.Contains(w.En, "ink:") {
		t.Errorf("bad ink: %v", err)
	}
	m, err := s.Publish(&Meta{Title: "t"}, func(put func(string, io.Reader) error) error {
		return put("w.ink", strings.NewReader(inkOK))
	})
	if err != nil {
		t.Fatal(err)
	}
	if p, err := s.Thumb(context.Background(), m.ID, 1); err != nil || !strings.HasSuffix(p, ".jpg") {
		t.Errorf("a whiteboard's thumbnail: %q %v", p, err)
	}
	if e := pickEntry("", []string{"a.png", "w.ink"}); e != "w.ink" {
		t.Errorf("entry %s", e)
	}
	if e := pickEntry("", []string{"index.html", "w.ink"}); e != "index.html" {
		t.Errorf("entry %s", e)
	}
	if e := pickEntry("", []string{"b.canvas", "handwriting/a.ink"}); e != "b.canvas" {
		t.Errorf("entry %s", e)
	}
}

func FuzzParseInk(f *testing.F) {
	f.Add([]byte(inkOK))
	f.Add([]byte(`{"ink":1,"strokes":[{"id":"a","tool":"pen","color":"ink","width":4,"points":[0,0]}]}`))
	f.Fuzz(func(t *testing.T, b []byte) {
		d, err := ParseInk(b)
		if err != nil {
			return
		}
		InkSVG(d)
		if _, _, w, h := InkBounds(d); !(w > 0 && h > 0) {
			t.Fatalf("bounds %v %v", w, h)
		}
	})
}
