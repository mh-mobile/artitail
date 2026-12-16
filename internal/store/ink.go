package store

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"io"
	"math"
	"os"
	"path"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Ink is a whiteboard's, or the owner's handwriting on a board: freehand strokes, a .ink file (JSON). The strokes'
// points are the truth; the SVG and PNG are drawn from them here (InkSVG, InkImage), so every picture of it is the
// same, and nothing in it can run.
//
//	{"ink":1,"strokes":[{"id":"k3f9a0x2","tool":"pen","color":"ink","width":4,"points":[0,0,10.5,3]}]}
//
// tool: pen or marker (drawn at 35 %). color: "ink" (the text's: dark on paper, light on a dark screen), "1"–"6"
// (the board's presets) or #rrggbb. points: x0,y0,x1,y1,…
type Ink struct {
	Ink     float64  `json:"ink"` // 1 (1.0 too, as JSON.parse reads it)
	Strokes []Stroke `json:"strokes"`
}

type Stroke struct {
	ID     string    `json:"id"`
	Tool   string    `json:"tool"`
	Color  string    `json:"color"`
	Width  float64   `json:"width"`
	Points []float64 `json:"points"`
}

const (
	InkMax          = 4 << 20
	inkMaxStrokes   = 20000
	inkMaxPoints    = 500000 // pairs, of all strokes
	inkPad          = 16     // around the strokes, in InkBounds
	inkMarkerAlpha  = 0.35
	inkPaperColor   = "#ffffff"
	inkInkColor     = "#1d1d1f"
	inkRasterBudget = 5e7 // pixels a drawing may visit (InkImage halves its size until it fits)
)

var inkID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

var inkShape = jsonShape{
	names: map[string][]string{"top": {"ink", "strokes"}, "stroke": strings.Fields("id tool color width points")},
	lists: map[string]int{"strokes": inkMaxStrokes},
	many: func(bad func(ja, en string, a ...any) error) error {
		return bad("線は %d 本までです", "%d strokes at most", inkMaxStrokes)
	},
	what:   "ink",
	noNull: true,
}

// IsInk: a .ink file.
func IsInk(name string) bool { return strings.EqualFold(path.Ext(name), ".ink") }

// ParseInk reads ink, refusing what the apps would read otherwise or can't draw: keys of its own (no second truth),
// ids missing, taken twice or not [A-Za-z0-9_-]{1,64}, a tool, color or width that isn't one, points not in pairs
// or past the plane, too many.
func ParseInk(b []byte) (*Ink, error) {
	bad := func(ja, en string, a ...any) error {
		return Words{"手書き: " + fmt.Sprintf(ja, a...), "ink: " + fmt.Sprintf(en, a...)}
	}
	if len(b) > InkMax {
		return nil, bad("大きすぎます（%d MB まで）", "too large (%d MB at most)", InkMax>>20)
	}
	if !utf8.Valid(b) {
		return nil, bad("UTF-8 ではありません", "not UTF-8")
	}
	if loneSurrogate(b) {
		return nil, bad("対になっていない \\u エスケープ（サロゲート）があります", "a \\u escape is half a surrogate pair")
	}
	if err := scanJSON(b, bad, inkShape); err != nil {
		return nil, err
	}
	var d Ink
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&d); err != nil {
		return nil, bad("読めません（%v）", "can't be read (%v)", err)
	}
	if d.Ink != 1 {
		return nil, bad(`"ink": 1 がありません（この形式の版）`, `"ink": 1 is missing (the format's version)`)
	}
	ids, points := map[string]bool{}, 0
	for i, s := range d.Strokes {
		if !inkID.MatchString(s.ID) || ids[s.ID] {
			return nil, bad("%d 番目の線の id が空か、ほかと同じか、英数字と _ - の 64 文字までではありません", "stroke %d: id empty, taken, or not up to 64 of A-Z a-z 0-9 _ -", i+1)
		}
		ids[s.ID] = true
		if s.Tool != "pen" && s.Tool != "marker" {
			return nil, bad("線 %s の tool は pen か marker です", "stroke %s: tool is pen or marker", s.ID)
		}
		if s.Color != "ink" && BoardColor(s.Color) == "" {
			return nil, bad(`線 %s の color は "ink"、"1"〜"6" か "#RRGGBB" です`, `stroke %s: color is "ink", "1" to "6" or "#RRGGBB"`, s.ID)
		}
		if !(s.Width >= 0.5 && s.Width <= 200) {
			return nil, bad("線 %s の width は 0.5〜200 です", "stroke %s: width is 0.5 to 200", s.ID)
		}
		if len(s.Points) < 2 || len(s.Points)%2 != 0 {
			return nil, bad("線 %s の points は x, y の組で、1 組以上です", "stroke %s: points are x, y pairs, one at least", s.ID)
		}
		for _, v := range s.Points {
			if math.Abs(v) > boardMaxCoord {
				return nil, bad("線 %s の点が範囲外です（どれも %g まで）", "stroke %s: a point out of range (each up to %g)", s.ID, boardMaxCoord)
			}
		}
		if points += len(s.Points) / 2; points > inkMaxPoints {
			return nil, bad("点は全部で %d 個までです", "%d points in all at most", inkMaxPoints)
		}
	}
	return &d, nil
}

// readInk reads and parses the ink at p (at most one byte past InkMax).
func readInk(p string) (*Ink, error) {
	f, err := os.Open(p)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, InkMax+1))
	if err != nil {
		return nil, err
	}
	return ParseInk(b)
}

// InkBounds is the box the strokes take, their widths and inkPad around them; 0 0 1 1 for none. The apps work it
// out the same way (a board's node maps it onto its own box).
func InkBounds(d *Ink) (x, y, w, h float64) {
	x0, y0, x1, y1 := math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)
	for _, s := range d.Strokes {
		r := s.Width / 2
		for i := 0; i+1 < len(s.Points); i += 2 {
			x0, y0 = min(x0, s.Points[i]-r), min(y0, s.Points[i+1]-r)
			x1, y1 = max(x1, s.Points[i]+r), max(y1, s.Points[i+1]+r)
		}
	}
	if math.IsInf(x0, 1) {
		return 0, 0, 1, 1
	}
	return x0 - inkPad, y0 - inkPad, x1 - x0 + 2*inkPad, y1 - y0 + 2*inkPad
}

var inkPresets = map[string]string{"1": "#e5484d", "2": "#f76b15", "3": "#e2a336", "4": "#30a46c", "5": "#0ea5b7", "6": "#8b5cf6"}

// InkColor is a stroke's color as #rrggbb, on paper (ink is dark).
func InkColor(c string) string {
	if p, ok := inkPresets[c]; ok {
		return p
	}
	if c == "ink" || BoardColor(c) == "" {
		return inkInkColor
	}
	return strings.ToLower(c)
}

// InkSVG draws the ink as SVG on white paper: each stroke a curve through its points' midpoints (as the apps draw
// it), widths in the ink's units, the view its bounds.
func InkSVG(d *Ink) []byte {
	x, y, w, h := InkBounds(d)
	num := func(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) }
	var b bytes.Buffer
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" viewBox="%s %s %s %s" width="%s" height="%s" fill="none" stroke-linecap="round" stroke-linejoin="round">`, num(x), num(y), num(w), num(h), num(w), num(h))
	fmt.Fprintf(&b, `<rect x="%s" y="%s" width="%s" height="%s" fill="%s"/>`, num(x), num(y), num(w), num(h), inkPaperColor)
	for _, s := range d.Strokes {
		op := ""
		if s.Tool == "marker" {
			op = fmt.Sprintf(` stroke-opacity="%g"`, inkMarkerAlpha)
		}
		fmt.Fprintf(&b, `<path d="%s" stroke="%s" stroke-width="%s"%s/>`, inkPath(s.Points), InkColor(s.Color), num(s.Width), op)
	}
	b.WriteString("</svg>\n")
	return b.Bytes()
}

// inkPath: M the first point, a quadratic curve to each midpoint with the point between as its control, L the last.
// One point: a dot (a zero-length line, which round caps draw).
func inkPath(p []float64) string {
	f := func(v float64) string { return strconv.FormatFloat(v, 'f', 1, 64) }
	n := len(p) / 2
	var b strings.Builder
	b.WriteString("M" + f(p[0]) + " " + f(p[1]))
	if n == 1 {
		b.WriteString("l0 0")
		return b.String()
	}
	for i := 1; i < n-1; i++ {
		x, y, nx, ny := p[2*i], p[2*i+1], p[2*i+2], p[2*i+3]
		b.WriteString("Q" + f(x) + " " + f(y) + " " + f((x+nx)/2) + " " + f((y+ny)/2))
	}
	b.WriteString("L" + f(p[2*n-2]) + " " + f(p[2*n-1]))
	return b.String()
}

// InkImage draws the ink on white paper, its bounds fitted into side×side pixels (square: centered on paper) or,
// if not square, into an image whose long side is side. Each stroke is its points joined by straight segments,
// each pixel covered by how near it is to the nearest segment (round ends for free); a stroke is laid on at once,
// so a marker's crossings aren't darker. The size is halved until the pixels visited fit inkRasterBudget.
// ponytail: distance to each segment over its box; golang.org/x/image/vector if it gets slow.
func InkImage(d *Ink, side int, square bool) *image.RGBA {
	bx, by, bw, bh := InkBounds(d)
	var w, h int
	var scale float64
	for {
		scale = float64(side) / max(bw, bh)
		w, h = side, side
		if !square {
			w, h = max(1, int(math.Round(bw*scale))), max(1, int(math.Round(bh*scale)))
		}
		if side <= 32 || inkWork(d, scale, float64(w*h)) <= inkRasterBudget {
			break
		}
		side /= 2
	}
	ox, oy := (float64(w)-bw*scale)/2-bx*scale, (float64(h)-bh*scale)/2-by*scale
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for i := range img.Pix {
		img.Pix[i] = 255
	}
	for _, s := range d.Strokes {
		inkStroke(img, s, scale, ox, oy)
	}
	return img
}

// inkWork: about how many pixels drawing d at scale on an image of area pixels visits: each segment's box, and
// each stroke's box twice (its coverage made, then laid on).
func inkWork(d *Ink, scale, area float64) float64 {
	var n float64
	for _, s := range d.Strokes {
		r := s.Width*scale/2 + 1
		p := s.Points
		x0, y0, x1, y1 := p[0], p[1], p[0], p[1]
		for i := 0; i+1 < len(p); i += 2 {
			j := max(i-2, 0)
			n += (math.Abs(p[i]-p[j])*scale + 2*r) * (math.Abs(p[i+1]-p[j+1])*scale + 2*r)
			x0, y0, x1, y1 = min(x0, p[i]), min(y0, p[i+1]), max(x1, p[i]), max(y1, p[i+1])
		}
		n += 2 * min((x1-x0)*scale+2*r, math.Sqrt(area)*2) * min((y1-y0)*scale+2*r, math.Sqrt(area)*2)
	}
	return n
}

func inkStroke(img *image.RGBA, s Stroke, scale, ox, oy float64) {
	r := max(s.Width*scale/2, 0.5)
	pts := make([][2]float64, 0, len(s.Points)/2)
	x0, y0, x1, y1 := math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)
	for i := 0; i+1 < len(s.Points); i += 2 {
		x, y := s.Points[i]*scale+ox, s.Points[i+1]*scale+oy
		pts = append(pts, [2]float64{x, y})
		x0, y0, x1, y1 = min(x0, x), min(y0, y), max(x1, x), max(y1, y)
	}
	b := img.Bounds()
	mx0, my0 := max(int(math.Floor(x0-r-1)), b.Min.X), max(int(math.Floor(y0-r-1)), b.Min.Y)
	mx1, my1 := min(int(math.Ceil(x1+r+1)), b.Max.X), min(int(math.Ceil(y1+r+1)), b.Max.Y)
	if mx0 >= mx1 || my0 >= my1 {
		return
	}
	mw := mx1 - mx0
	cover := make([]float32, mw*(my1-my0)) // this stroke's, laid on at the end
	seg := func(a, c [2]float64) {
		sx0, sy0 := max(int(math.Floor(min(a[0], c[0])-r-1)), mx0), max(int(math.Floor(min(a[1], c[1])-r-1)), my0)
		sx1, sy1 := min(int(math.Ceil(max(a[0], c[0])+r+1)), mx1), min(int(math.Ceil(max(a[1], c[1])+r+1)), my1)
		dx, dy := c[0]-a[0], c[1]-a[1]
		l := dx*dx + dy*dy
		for py := sy0; py < sy1; py++ {
			for px := sx0; px < sx1; px++ {
				qx, qy := float64(px)+0.5, float64(py)+0.5
				t := 0.0
				if l > 0 {
					t = min(max(((qx-a[0])*dx+(qy-a[1])*dy)/l, 0), 1)
				}
				dist := math.Hypot(qx-(a[0]+t*dx), qy-(a[1]+t*dy))
				if v := float32(min(max(r+0.5-dist, 0), 1)); v > cover[(py-my0)*mw+px-mx0] {
					cover[(py-my0)*mw+px-mx0] = v
				}
			}
		}
	}
	if len(pts) == 1 {
		seg(pts[0], pts[0])
	}
	for i := 1; i < len(pts); i++ {
		seg(pts[i-1], pts[i])
	}
	c := parseHex(InkColor(s.Color))
	alpha := float32(1)
	if s.Tool == "marker" {
		alpha = inkMarkerAlpha
	}
	for py := my0; py < my1; py++ {
		for px := mx0; px < mx1; px++ {
			a := cover[(py-my0)*mw+px-mx0] * alpha
			if a == 0 {
				continue
			}
			o := img.PixOffset(px, py)
			for k, v := range []uint8{c.R, c.G, c.B} {
				img.Pix[o+k] = uint8(float32(img.Pix[o+k])*(1-a) + float32(v)*a + 0.5)
			}
		}
	}
}

func parseHex(h string) color.RGBA {
	v, _ := strconv.ParseUint(strings.TrimPrefix(h, "#"), 16, 32)
	return color.RGBA{uint8(v >> 16), uint8(v >> 8), uint8(v), 255}
}

// IsHandwriting: a file the apps write for the owner's handwriting on a board (handwriting/…: .ink, .png before).
func IsHandwriting(f string) bool { return strings.HasPrefix(FoldName(f), "handwriting/") }
