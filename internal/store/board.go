package store

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"os"
	"path"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

// A board is a JSON Canvas 1.0 file (.canvas, https://jsoncanvas.org): nodes on a plane, edges between them.
// Unknown keys and node types are kept by whoever edits it (the app keeps the file's own JSON), so only what
// drawing it needs is checked here.
type Board struct {
	Nodes []BoardNode `json:"nodes"`
	Edges []BoardEdge `json:"edges"`
}

type BoardNode struct {
	ID         string  `json:"id"`
	Type       string  `json:"type"` // text, file, link, group (another: drawn as a box)
	X          float64 `json:"x"`
	Y          float64 `json:"y"`
	Width      float64 `json:"width"`
	Height     float64 `json:"height"`
	Color      string  `json:"color"`
	Text       string  `json:"text"`       // text: Markdown
	File       string  `json:"file"`       // file: a file of the same version, by its path
	URL        string  `json:"url"`        // link
	Label      string  `json:"label"`      // group
	Background string  `json:"background"` // group: an image of the same version
}

type BoardEdge struct {
	ID       string `json:"id"`
	FromNode string `json:"fromNode"`
	FromSide string `json:"fromSide"`
	FromEnd  string `json:"fromEnd"`
	ToNode   string `json:"toNode"`
	ToSide   string `json:"toSide"`
	ToEnd    string `json:"toEnd"`
	Color    string `json:"color"`
	Label    string `json:"label"`
}

const (
	BoardMax      = 2 << 20 // bytes of a .canvas file (as Markdown's: it is drawn on every request)
	boardMaxNodes = 2000
	boardMaxEdges = 4000
	boardMaxCoord = 1e6 // |x|, |y|, width and height: drawing works out a plane from them
	boardMaxDepth = 64  // JSON nesting (the app's decoder stops at 512)
	boardMaxKeys  = 256 // keys of one object: a node's own and those another app keeps in it
)

var boardColor = regexp.MustCompile(`^(#[0-9a-fA-F]{6}|[1-6])$`)

// IsBoard: a .canvas file.
func IsBoard(name string) bool { return strings.EqualFold(path.Ext(name), ".canvas") }

// BoardColor is a color as it may go into a page: "1"–"6" (a preset) or #rrggbb; "" for anything else.
func BoardColor(c string) string {
	if boardColor.MatchString(c) {
		return c
	}
	return ""
}

// ParseBoard reads a board, refusing one that can't be drawn, or that the app would read otherwise (see
// scanJSON): ids missing or taken twice, a node with no size or past the plane, a color that isn't one. Ids in
// its words are cut to 40 characters (they go to the log too).
func ParseBoard(b []byte) (*Board, error) {
	bad := func(ja, en string, a ...any) error {
		return Words{"ボード: " + fmt.Sprintf(ja, a...), "board: " + fmt.Sprintf(en, a...)}
	}
	if len(b) > BoardMax {
		return nil, bad("大きすぎます（%d MB まで）", "too large (%d MB at most)", BoardMax>>20)
	}
	if !utf8.Valid(b) { // Go would read it with U+FFFD in place; the app wouldn't read it at all
		return nil, bad("UTF-8 ではありません", "not UTF-8")
	}
	if loneSurrogate(b) {
		return nil, bad("対になっていない \\u エスケープ（サロゲート）があります", "a \\u escape is half a surrogate pair")
	}
	if err := scanJSON(b, bad, boardShape); err != nil {
		return nil, err
	}
	var d Board
	if err := json.Unmarshal(b, &d); err != nil {
		return nil, bad("JSON Canvas として読めません（%v）", "not JSON Canvas (%v)", err)
	}
	ids := map[string]bool{}
	for i, n := range d.Nodes {
		if n.ID == "" || ids[n.ID] {
			return nil, bad("%d 番目のノードの id が空か、ほかと同じです", "node %d: id empty or taken", i+1)
		}
		ids[n.ID] = true
		if !(n.Width > 0 && n.Height > 0) || max(math.Abs(n.X), math.Abs(n.Y), n.Width, n.Height) > boardMaxCoord {
			return nil, bad("ノード %.40q の位置か大きさが範囲外です（幅と高さは 0 より大きく、どれも %g まで）", "node %.40q: position or size out of range (width and height above 0, each up to %g)", n.ID, boardMaxCoord)
		}
		if n.Color != "" && BoardColor(n.Color) == "" {
			return nil, bad("ノード %.40q の color は \"1\"〜\"6\" か \"#RRGGBB\" です", "node %.40q: color is \"1\" to \"6\" or \"#RRGGBB\"", n.ID)
		}
	}
	edges := map[string]bool{}
	for i, e := range d.Edges {
		if e.ID == "" || edges[e.ID] {
			return nil, bad("%d 番目の線の id が空か、ほかと同じです", "edge %d: id empty or taken", i+1)
		}
		edges[e.ID] = true
		if e.Color != "" && BoardColor(e.Color) == "" {
			return nil, bad("線 %.40q の color は \"1\"〜\"6\" か \"#RRGGBB\" です", "edge %.40q: color is \"1\" to \"6\" or \"#RRGGBB\"", e.ID)
		}
	}
	return &d, nil
}

// jsonShape is what scanJSON checks a file's JSON against: names holds the keys spelled exactly, by what holds
// them ("top", or a list's element: "node" for "nodes"); lists the top's arrays of objects, with their most
// elements; many the refusal of a list past that.
type jsonShape struct {
	names  map[string][]string
	lists  map[string]int
	many   func(bad func(ja, en string, a ...any) error) error
	what   string // the format, in "not <what>"
	noNull bool   // null nowhere (Go reads it as 0 or "", JavaScript as null: the apps would differ)
}

var boardShape = jsonShape{
	names: map[string][]string{
		"top":  strings.Fields("nodes edges"),
		"node": strings.Fields("id type x y width height color text file url label background"),
		"edge": strings.Fields("id fromNode fromSide fromEnd toNode toSide toEnd color label"),
	},
	lists: map[string]int{"nodes": boardMaxNodes, "edges": boardMaxEdges},
	many: func(bad func(ja, en string, a ...any) error) error {
		return bad("ノードは %d 個、線は %d 本までです", "%d nodes and %d edges at most", boardMaxNodes, boardMaxEdges)
	},
	what: "JSON Canvas",
}

// scanJSON walks b once, building nothing, so that what can't be read costs little (a board is drawn on every
// request): a JSON object; each object's keys once (Go reads a key given twice by its last value, the app by its
// first: they would draw two pictures) and the shape's names spelled as it spells them (Go would take "ID" as
// id); numbers a float64 holds (the app can't read 1e400); nesting and an object's keys bounded; no more list
// elements than the shape allows, counted as they come.
func scanJSON(b []byte, bad func(ja, en string, a ...any) error, shape jsonShape) error {
	names := shape.names
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.UseNumber()
	// in: what the value is: the board ("top"), its nodes or edges (an array), one of them, or anything else ("")
	var value func(depth int, in string) error
	value = func(depth int, in string) error {
		t, err := dec.Token()
		if err != nil {
			return err
		}
		switch t := t.(type) {
		case nil:
			if shape.noNull {
				return bad("null は書けません", "null isn't allowed")
			}
		case json.Number:
			if _, err := strconv.ParseFloat(string(t), 64); err != nil {
				return bad("数 %.40s は大きすぎます", "number %.40s out of range", string(t))
			}
			return nil
		case json.Delim:
			if depth > boardMaxDepth {
				return bad("入れ子が深すぎます（%d 段まで）", "nested too deep (%d levels at most)", boardMaxDepth)
			}
			if t == '[' {
				for n := 1; dec.More(); n++ {
					if most, ok := shape.lists[in]; ok && n > most {
						return shape.many(bad)
					}
					if err := value(depth+1, strings.TrimSuffix(in, "s")); err != nil {
						return err
					}
				}
			} else {
				keys := map[string]bool{}
				for dec.More() {
					k, err := dec.Token()
					if err != nil {
						return err
					}
					key, _ := k.(string)
					if keys[key] {
						return bad("キー %.40q が 2 回あります", "key %.40q is given twice", key)
					}
					if len(keys) == boardMaxKeys {
						return bad("1 つのオブジェクトのキーは %d 個までです", "%d keys in an object at most", boardMaxKeys)
					}
					keys[key] = true
					for _, n := range names[in] {
						if key != n && strings.EqualFold(key, n) {
							return bad("キー %.40q は %q と書きます", "key %.40q is written %q", key, n)
						}
					}
					child := ""
					if _, ok := shape.lists[key]; ok && in == "top" {
						child = key
					}
					if err := value(depth+1, child); err != nil {
						return err
					}
				}
			}
			_, err := dec.Token() // the ] or } that closes it
			return err
		}
		return nil
	}
	if !bytes.HasPrefix(bytes.TrimLeft(b, " \t\r\n"), []byte("{")) {
		return bad("%s として読めません（JSON のオブジェクトではありません）", "not %s (not a JSON object)", shape.what)
	}
	if err := value(1, "top"); err != nil {
		if _, ok := err.(Words); ok {
			return err
		}
		return bad("%s として読めません（%v）", "not %s (%v)", shape.what, err)
	}
	if _, err := dec.Token(); err != io.EOF {
		return bad("JSON のあとに続きがあります", "more after the JSON")
	}
	return nil
}

// loneSurrogate: a \uD800–\uDFFF escape that isn't half of a pair. Go reads it as U+FFFD; the app can't read the
// file at all.
func loneSurrogate(b []byte) bool {
	hex4 := func(i int) rune {
		if i+4 > len(b) {
			return -1
		}
		r, err := strconv.ParseUint(string(b[i:i+4]), 16, 32)
		if err != nil {
			return -1
		}
		return rune(r)
	}
	for i := 0; i < len(b); i++ {
		if b[i] != '\\' {
			continue
		}
		if i++; i >= len(b) || b[i] != 'u' { // what is escaped: \\ is a backslash, not another escape's start
			continue
		}
		switch r := hex4(i + 1); {
		case r >= 0xDC00 && r <= 0xDFFF:
			return true
		case r >= 0xD800 && r < 0xDC00:
			if i+6 >= len(b) || b[i+5] != '\\' || b[i+6] != 'u' {
				return true
			}
			if lo := hex4(i + 7); lo < 0xDC00 || lo > 0xDFFF {
				return true
			}
			i += 10 // past the low half: not read again as one alone
		}
	}
	return false
}

// checkBoard reads the board at p (at most one byte past BoardMax) and says why it can't be drawn; else the
// files of its version it shows (file nodes, groups' backgrounds).
func checkBoard(p string) ([]string, error) {
	f, err := os.Open(p)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, BoardMax+1))
	if err != nil {
		return nil, err
	}
	d, err := ParseBoard(b)
	if err != nil {
		return nil, err
	}
	var shows []string
	for _, n := range d.Nodes {
		for _, x := range []string{n.File, n.Background} {
			if p := BoardFile(x); p != "" {
				shows = append(shows, p)
			}
		}
	}
	return shows, nil
}

// BoardFile is a file node's path as a name in its version ("" for one that would leave it: /x, ../x).
func BoardFile(p string) string {
	c, err := cleanPath(p)
	if err != nil || p == "" {
		return ""
	}
	return c
}
