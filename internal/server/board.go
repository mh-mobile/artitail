package server

import (
	"bytes"
	"cmp"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"math"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"

	"artitail/internal/store"
)

// A file put on a board on the web (このボードに置く) is in a folder of its own, files/<id>/: shown by its name
var putName = regexp.MustCompile(`^files/[0-9a-f]{16}/`)

// Boards drawn at once: each reads its file (2 MB at most) and builds its page on every request
var boardSlot, boardPublic = make(chan struct{}, 4), make(chan struct{}, 4)

func boardSlots(r *http.Request) chan struct{} {
	if isPublic(r.Context()) {
		return boardPublic // the share links' readers have their own (as mdPublic)
	}
	return boardSlot
}

// serveBoard shows a board (.canvas) as a page without scripts: its nodes where they are, its edges as curves,
// fitted to the width. Text is shown as written (not as Markdown: the app draws that). One that can't be read
// (kept from before boards were checked) shows its source, as one does while others are drawn for mdWait.
func serveBoard(w http.ResponseWriter, r *http.Request, f *os.File, title, origin string) {
	slot := boardSlots(r)
	select {
	case slot <- struct{}{}:
		defer func() { <-slot }()
	case <-time.After(mdWait):
		serveSource(w, io.LimitReader(f, store.BoardMax+1), title) // as much as is drawn: a file kept from before may be any size
		return
	case <-r.Context().Done():
		return
	}
	b, err := io.ReadAll(io.LimitReader(f, store.BoardMax+1))
	if err != nil {
		serverErr(w, r, "files", err)
		return
	}
	d, err := store.ParseBoard(b)
	if err != nil {
		serveSource(w, bytes.NewReader(b), title)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	// Images only from this artifact's files (a file node's), never from another site: it would learn who looked
	w.Header().Set("Content-Security-Policy", "sandbox allow-popups allow-popups-to-escape-sandbox; default-src 'none'; style-src 'unsafe-inline'; img-src "+origin+" data:")
	// From the page's folder up to the version's, as the browser sees the URL: /<id>/v<n>/ and /s/<token>/
	// are three slashes, and an escaped one (sub%2Fb.canvas) is no folder to it
	w.Write(boardPage(d, title, strings.Repeat("../", max(strings.Count(r.URL.EscapedPath(), "/")-3, 0))))
}

// The presets "1" to "6": red, orange, yellow, green, cyan, purple (as JSON Canvas names them)
var boardPresets = map[string]string{"1": "#e5484d", "2": "#f76b15", "3": "#e2a336", "4": "#30a46c", "5": "#0ea5b7", "6": "#8b5cf6"}

func boardCSS(c string) string {
	if c = store.BoardColor(c); c == "" {
		return ""
	}
	if p, ok := boardPresets[c]; ok {
		return p
	}
	return c
}

// boardPage lays the board out in its own units: the page is the board's box (and a margin), as wide as the
// window but never wider than the board itself, nor narrower than 40% of it (past that the page scrolls:
// text would be too small to read). up is the way from the board's folder to the version's (file nodes).
func boardPage(d *store.Board, title, up string) []byte {
	const pad = 40
	x0, y0, x1, y1 := math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)
	at := map[string]store.BoardNode{}
	for _, n := range d.Nodes {
		x0, y0, x1, y1 = min(x0, n.X), min(y0, n.Y), max(x1, n.X+n.Width), max(y1, n.Y+n.Height)
		at[n.ID] = n
	}
	if len(d.Nodes) == 0 {
		x0, y0, x1, y1 = 0, 0, 0, 0
	}
	x0, y0 = x0-pad, y0-pad
	W, H := x1+pad-x0, y1+pad-y0
	pct := func(v, of float64) string { return fmt.Sprintf("%.4f%%", v/of*100) }
	var b bytes.Buffer // the body: its head goes before it at the end, in the language of what it shows
	fmt.Fprintf(&b, `<main class="b" style="--u:calc(100cqw / %.2f);width:min(%.0fpx,max(100%%,%.0fpx));aspect-ratio:%.2f/%.2f">`, W, W, W*0.4, W, H)
	node := func(n store.BoardNode) {
		cls := "n"
		switch n.Type {
		case "group":
			cls += " g"
		case "file":
			cls += " f"
		}
		fmt.Fprintf(&b, `<div class="%s" style="left:%s;top:%s;width:%s;height:%s`, cls, pct(n.X-x0, W), pct(n.Y-y0, H), pct(n.Width, W), pct(n.Height, H))
		if c := boardCSS(n.Color); c != "" {
			b.WriteString(";--c:" + c)
		}
		b.WriteString(`">`)
		switch n.Type {
		case "text":
			b.WriteString(html.EscapeString(n.Text))
		case "group":
			if p := store.BoardFile(n.Background); p != "" && isImage(p) {
				b.WriteString(`<img class="bg" alt="" src="` + html.EscapeString(up+"./"+escapePath(p)) + `">`)
			}
			if n.Label != "" {
				b.WriteString(`<b>` + html.EscapeString(n.Label) + `</b>`)
			}
		case "file":
			p := store.BoardFile(n.File)
			switch {
			case p == "":
				b.WriteString(html.EscapeString(n.File))
			case isImage(p), store.IsInk(p): // ink: its SVG (serveInk)
				q := ""
				if store.IsInk(p) {
					q = "?render"
				}
				b.WriteString(`<img loading="lazy" alt="` + html.EscapeString(p) + `" src="` + html.EscapeString(up+"./"+escapePath(p)+q) + `">`)
			default:
				q := ""
				if isMarkdown(p) || store.IsBoard(p) {
					q = "?render"
				}
				b.WriteString(`<a target="_blank" href="` + html.EscapeString(up+"./"+escapePath(p)+q) + `">` + html.EscapeString(cmp.Or(strings.TrimSpace(n.Label), putName.ReplaceAllString(p, ""))) + `</a>`)
			}
		case "link":
			if u, err := url.Parse(n.URL); err == nil && (u.Scheme == "https" || u.Scheme == "http") && u.Host != "" {
				b.WriteString(`<a target="_blank" rel="noopener" href="` + html.EscapeString(n.URL) + `">` + html.EscapeString(n.URL) + `</a>`)
			} else {
				b.WriteString(html.EscapeString(n.URL))
			}
		}
		b.WriteString("</div>")
	}
	// Groups first, under the edges; the others over them, each in the file's order (JSON Canvas: back to front)
	for _, n := range d.Nodes {
		if n.Type == "group" {
			node(n)
		}
	}
	fmt.Fprintf(&b, `<svg viewBox="0 0 %.2f %.2f" aria-hidden="true">`, W, H)
	var drawn []store.BoardEdge
	for _, e := range d.Edges {
		from, ok1 := at[e.FromNode]
		to, ok2 := at[e.ToNode]
		if !ok1 || !ok2 {
			continue // a node it names isn't there: nothing to draw it between
		}
		drawn = append(drawn, e)
		fs, ts := e.FromSide, e.ToSide
		if fs == "" || ts == "" { // the sides that face each other
			dx, dy := (to.X+to.Width/2)-(from.X+from.Width/2), (to.Y+to.Height/2)-(from.Y+from.Height/2)
			a, z := "bottom", "top"
			if math.Abs(dx) > math.Abs(dy) {
				a, z = "right", "left"
				if dx < 0 {
					a, z = z, a
				}
			} else if dy < 0 {
				a, z = z, a
			}
			fs, ts = cmp.Or(fs, a), cmp.Or(ts, z)
		}
		px, py, nx, ny := side(from, fs, x0, y0)
		qx, qy, mx, my := side(to, ts, x0, y0)
		k := max(40, math.Hypot(qx-px, qy-py)/3)
		c1x, c1y, c2x, c2y := px+nx*k, py+ny*k, qx+mx*k, qy+my*k
		col := cmp.Or(boardCSS(e.Color), "var(--edge)")
		fmt.Fprintf(&b, `<path d="M%.1f %.1fC%.1f %.1f %.1f %.1f %.1f %.1f" fill="none" stroke="%s" stroke-width="2.5"/>`, px, py, c1x, c1y, c2x, c2y, qx, qy, col)
		if e.ToEnd != "none" {
			arrow(&b, qx, qy, -mx, -my, col)
		}
		if e.FromEnd == "arrow" {
			arrow(&b, px, py, -nx, -ny, col)
		}
		if e.Label != "" {
			fmt.Fprintf(&b, `<text x="%.1f" y="%.1f">%s</text>`, (px+3*c1x+3*c2x+qx)/8, (py+3*c1y+3*c2y+qy)/8, html.EscapeString(e.Label))
		}
	}
	b.WriteString("</svg>")
	for _, n := range d.Nodes {
		if n.Type != "group" {
			node(n)
		}
	}
	// The drawing is hidden from screen readers: they read each edge drawn from a list instead (its ends, the way
	// it points, its label), as the page's language says it
	lang := pageLang(title + b.String())
	say := func(ja, en string) string {
		if lang == "ja" {
			return ja
		}
		return en
	}
	names := map[string]string{} // each node's made once: a long text can be the end of thousands of edges
	name := func(n store.BoardNode) string {
		if s, ok := names[n.ID]; ok {
			return s
		}
		s := strings.Join(strings.Fields(cmp.Or(strings.TrimSpace(n.Label), n.Text, putName.ReplaceAllString(n.File, ""), n.URL)), " ")
		names[n.ID] = clip(cmp.Or(s, n.Type), 60)
		return names[n.ID]
	}
	if len(drawn) > 0 {
		b.WriteString(`<ul class="sr" aria-label="` + say("つながり", "Connections") + `">`)
		for _, e := range drawn {
			a, z, way := name(at[e.FromNode]), name(at[e.ToNode]), say("「%s」から「%s」へ", "“%s” to “%s”")
			if to, from := e.ToEnd != "none", e.FromEnd == "arrow"; to == from {
				way = say("「%s」と「%s」", "“%s” and “%s”")
			} else if from {
				a, z = z, a
			}
			s := fmt.Sprintf(way, a, z)
			if e.Label != "" {
				s += say("：", ": ") + e.Label
			}
			b.WriteString("<li>" + html.EscapeString(s) + "</li>")
		}
		b.WriteString("</ul>")
	}
	b.WriteString("</main></body></html>")
	return append([]byte(`<!doctype html><html lang="`+lang+`"><head><meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1"><meta name="color-scheme" content="light dark">
<title>`+html.EscapeString(title)+`</title><style>`+boardStyle+`</style></head><body>`), b.Bytes()...)
}

// side is the middle of a node's side, in the page's units, and the way out of it.
func side(n store.BoardNode, s string, x0, y0 float64) (x, y, nx, ny float64) {
	x, y = n.X-x0, n.Y-y0
	switch s {
	case "top":
		return x + n.Width/2, y, 0, -1
	case "bottom":
		return x + n.Width/2, y + n.Height, 0, 1
	case "left":
		return x, y + n.Height/2, -1, 0
	}
	return x + n.Width, y + n.Height/2, 1, 0 // right, and a side that isn't one
}

// arrow draws a head pointing (dx, dy) with its tip at (x, y).
func arrow(b *bytes.Buffer, x, y, dx, dy float64, col string) {
	const l, w = 14, 7
	fmt.Fprintf(b, `<path d="M%.1f %.1fL%.1f %.1fL%.1f %.1fZ" fill="%s"/>`, x, y, x-dx*l-dy*w, y-dy*l+dx*w, x-dx*l+dy*w, y-dy*l-dx*w, col)
}

const boardStyle = `
:root { --fg:#1d1d1f; --bg:#f5f5f7; --card:#fff; --line:#c7c7cc; --edge:#8e8e93; --link:#0a66d8; }
@media (prefers-color-scheme: dark) { :root { --fg:#f5f5f7; --bg:#000; --card:#1c1c1e; --line:#48484a; --edge:#8e8e93; --link:#4ea1ff; } }
html { background:var(--bg); color:var(--fg); font:15px/1.45 -apple-system, system-ui, sans-serif; -webkit-text-size-adjust:100%; }
body { margin:0; overflow:auto; }
.b { position:relative; container-type:inline-size; margin:0 auto; }
.b > svg { position:absolute; inset:0; width:100%; height:100%; overflow:visible; }
.b > svg text { font-size:15px; fill:var(--fg); text-anchor:middle; dominant-baseline:middle; paint-order:stroke; stroke:var(--bg); stroke-width:5px; stroke-linejoin:round; }
.n { position:absolute; box-sizing:border-box; overflow:auto; white-space:pre-wrap; overflow-wrap:anywhere;
  font-size:calc(15 * var(--u)); padding:calc(10 * var(--u)) calc(12 * var(--u));
  border:calc(2 * var(--u)) solid var(--c, var(--line)); border-radius:calc(10 * var(--u));
  background:color-mix(in srgb, var(--c, var(--card)) 12%, var(--card)); }
.n.g { background:color-mix(in srgb, var(--c, var(--line)) 10%, transparent); }
.n.g > b { position:relative; font-size:calc(17 * var(--u)); }
.n.f { padding:0; display:flex; align-items:center; justify-content:center; }
.n img { display:block; width:100%; height:100%; object-fit:contain; }
.n img.bg { position:absolute; inset:0; object-fit:cover; opacity:.5; }
a { color:var(--link); }
.sr { position:absolute; left:0; top:0; width:1px; height:1px; margin:0; padding:0; overflow:hidden; clip-path:inset(50%); white-space:nowrap; }
`

// editBoard makes ops on board b in turn and writes it again (Publish checks what it makes). Keys and values it
// isn't told to change stay, those no app here knows too; nodes and edges keep their order. Positions and sizes
// set are whole pixels. Each object's keys come out in name order (a map's): a diff of .canvas files is read
// with its keys in order anyway.
func editBoard(b []byte, ops []BoardOp) ([]byte, error) {
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.UseNumber()
	var d map[string]any
	if err := dec.Decode(&d); err != nil || d == nil {
		return nil, fmt.Errorf("the board isn't a JSON object: publish it again whole")
	}
	list := func(key string) ([]map[string]any, error) {
		var out []map[string]any
		a, ok := d[key].([]any)
		if d[key] != nil && !ok {
			return nil, fmt.Errorf("the board's %s isn't a list", key)
		}
		for _, v := range a {
			m, ok := v.(map[string]any)
			if !ok {
				return nil, fmt.Errorf("one of the board's %s isn't an object", key)
			}
			out = append(out, m)
		}
		return out, nil
	}
	nodes, err := list("nodes")
	if err != nil {
		return nil, err
	}
	edges, err := list("edges")
	if err != nil {
		return nil, err
	}
	find := func(in []map[string]any, id string) int {
		for i, m := range in {
			if m["id"] == id {
				return i
			}
		}
		return -1
	}
	// An id given is kept (Publish refuses one taken), else one is made
	newID := func(m map[string]any) {
		if m["id"] == nil {
			r := make([]byte, 8)
			rand.Read(r)
			m["id"] = hex.EncodeToString(r)
		}
	}
	// put sets k to v in m: nil removes it, a position or size is rounded to a whole pixel
	put := func(m map[string]any, k string, v any) error {
		switch k {
		case "x", "y", "width", "height":
			f, ok := v.(float64)
			if n, isNum := v.(json.Number); isNum {
				g, err := n.Float64()
				f, ok = g, err == nil
			}
			if !ok || math.IsNaN(f) || math.IsInf(f, 0) {
				return fmt.Errorf("%s: a number", k)
			}
			v = math.Round(f)
		case "type":
			if v == nil {
				return fmt.Errorf("type can't be removed")
			}
		}
		if v == nil {
			delete(m, k)
		} else {
			m[k] = v
		}
		return nil
	}
	for i, op := range ops {
		fail := func(err error) ([]byte, error) { return nil, fmt.Errorf("op %d (%s): %w", i+1, op.Op, err) }
		switch op.Op {
		case "add_node":
			if op.Node["type"] == nil || op.Node["x"] == nil || op.Node["y"] == nil {
				return fail(fmt.Errorf("node: type, x and y"))
			}
			n := map[string]any{"width": 260.0, "height": 120.0}
			for k, v := range op.Node {
				if err := put(n, k, v); err != nil {
					return fail(err)
				}
			}
			newID(n)
			nodes = append(nodes, n)
		case "update_node":
			j := find(nodes, op.ID)
			if j < 0 {
				return fail(fmt.Errorf("no node %.40q", op.ID))
			}
			if len(op.Set) == 0 {
				return fail(fmt.Errorf("set: the keys to change"))
			}
			for k, v := range op.Set {
				if k == "id" {
					return fail(fmt.Errorf("a node's id can't change: delete it and add another"))
				}
				if v == nil && (k == "x" || k == "y" || k == "width" || k == "height") {
					return fail(fmt.Errorf("%s can't be removed", k))
				}
				if err := put(nodes[j], k, v); err != nil {
					return fail(err)
				}
			}
		case "delete_node":
			if find(nodes, op.ID) < 0 {
				return fail(fmt.Errorf("no node %.40q", op.ID))
			}
			nodes = slices.DeleteFunc(nodes, func(m map[string]any) bool { return m["id"] == op.ID })
			edges = slices.DeleteFunc(edges, func(m map[string]any) bool { return m["fromNode"] == op.ID || m["toNode"] == op.ID })
		case "add_edge":
			for _, k := range []string{"fromNode", "toNode"} {
				id, _ := op.Edge[k].(string)
				if find(nodes, id) < 0 {
					return fail(fmt.Errorf("%s: no node %.40q", k, id))
				}
			}
			e := map[string]any{}
			for k, v := range op.Edge {
				if v != nil {
					e[k] = v
				}
			}
			newID(e)
			edges = append(edges, e)
		case "update_edge":
			j := find(edges, op.ID)
			if j < 0 {
				return fail(fmt.Errorf("no edge %.40q", op.ID))
			}
			if len(op.Set) == 0 {
				return fail(fmt.Errorf("set: the keys to change"))
			}
			for k, v := range op.Set {
				switch k {
				case "id":
					return fail(fmt.Errorf("an edge's id can't change: delete it and add another"))
				case "fromNode", "toNode":
					if id, _ := v.(string); find(nodes, id) < 0 {
						return fail(fmt.Errorf("%s: no node %.40q", k, id))
					}
				}
				if v == nil {
					delete(edges[j], k)
				} else {
					edges[j][k] = v
				}
			}
		case "delete_edge":
			if find(edges, op.ID) < 0 {
				return fail(fmt.Errorf("no edge %.40q", op.ID))
			}
			edges = slices.DeleteFunc(edges, func(m map[string]any) bool { return m["id"] == op.ID })
		default:
			return fail(fmt.Errorf("op: add_node, update_node, delete_node, add_edge, update_edge or delete_edge"))
		}
	}
	d["nodes"], d["edges"] = nodes, edges
	if nodes == nil {
		d["nodes"] = []any{}
	}
	if edges == nil {
		d["edges"] = []any{}
	}
	var out bytes.Buffer
	enc := json.NewEncoder(&out)
	enc.SetEscapeHTML(false) // a note's "<" stays "<"
	enc.SetIndent("", "  ")
	if err := enc.Encode(d); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}
