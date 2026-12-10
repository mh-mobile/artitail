package store

import (
	"cmp"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"os"
	"path"
	"regexp"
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

// ParseBoard reads a board, refusing one that can't be drawn: not a JSON object in UTF-8, a key spelled in
// another case, ids missing or taken twice, more nodes or edges than a page shows, a node with no size or past
// the plane, a color that isn't one. Ids in its words are cut to 40 characters (they go to the log too).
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
	// Go matches keys in any case ("ID" as id); JSON Canvas and the app don't: such a key is refused, not drawn
	var keys struct {
		Nodes []map[string]json.RawMessage `json:"nodes"`
		Edges []map[string]json.RawMessage `json:"edges"`
	}
	var top map[string]json.RawMessage
	if err := json.Unmarshal(b, &top); err != nil || top == nil {
		return nil, bad("JSON Canvas として読めません（JSON のオブジェクトではありません）", "not JSON Canvas (not a JSON object)")
	}
	var d Board
	if err := cmp.Or(json.Unmarshal(b, &keys), json.Unmarshal(b, &d)); err != nil {
		return nil, bad("JSON Canvas として読めません（%v）", "not JSON Canvas (%v)", err)
	}
	spelled := func(m map[string]json.RawMessage, names string) error {
		for k := range m {
			for _, n := range strings.Fields(names) {
				if k != n && strings.EqualFold(k, n) {
					return bad("キー %.40q は %q と書きます", "key %.40q is written %q", k, n)
				}
			}
		}
		return nil
	}
	if err := spelled(top, "nodes edges"); err != nil {
		return nil, err
	}
	for _, m := range keys.Nodes {
		if err := spelled(m, "id type x y width height color text file url label background"); err != nil {
			return nil, err
		}
	}
	for _, m := range keys.Edges {
		if err := spelled(m, "id fromNode fromSide fromEnd toNode toSide toEnd color label"); err != nil {
			return nil, err
		}
	}
	if len(d.Nodes) > boardMaxNodes || len(d.Edges) > boardMaxEdges {
		return nil, bad("ノードは %d 個、線は %d 本までです", "%d nodes and %d edges at most", boardMaxNodes, boardMaxEdges)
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

// checkBoard reads the board at p (at most one byte past BoardMax) and says why it can't be drawn.
func checkBoard(p string) error {
	f, err := os.Open(p)
	if err != nil {
		return err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, BoardMax+1))
	if err != nil {
		return err
	}
	_, err = ParseBoard(b)
	return err
}

// BoardFile is a file node's path as a name in its version ("" for one that would leave it: /x, ../x).
func BoardFile(p string) string {
	c, err := cleanPath(p)
	if err != nil || p == "" {
		return ""
	}
	return c
}
