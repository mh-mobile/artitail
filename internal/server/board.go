package server

import (
	"bytes"
	"cmp"
	"fmt"
	"html"
	"io"
	"math"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"artitail/internal/store"
)

// Boards drawn at once: each reads its file (2 MB at most) and builds its page on every request
var boardSlot = make(chan struct{}, 4)

// serveBoard shows a board (.canvas) as a page without scripts: its nodes where they are, its edges as curves,
// fitted to the width. Text is shown as written (not as Markdown: the app draws that). One that can't be read
// (kept from before boards were checked) shows its source, as one does while others are drawn for mdWait.
func serveBoard(w http.ResponseWriter, r *http.Request, f *os.File, title, origin string) {
	select {
	case boardSlot <- struct{}{}:
		defer func() { <-boardSlot }()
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
	var b bytes.Buffer
	b.WriteString(`<!doctype html><html lang="ja"><head><meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1"><meta name="color-scheme" content="light dark">
<title>` + html.EscapeString(title) + `</title><style>` + boardStyle + `</style></head><body>`)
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
			case isImage(p):
				b.WriteString(`<img loading="lazy" alt="` + html.EscapeString(p) + `" src="` + html.EscapeString(up+"./"+escapePath(p)) + `">`)
			default:
				q := ""
				if isMarkdown(p) || store.IsBoard(p) {
					q = "?render"
				}
				b.WriteString(`<a target="_blank" href="` + html.EscapeString(up+"./"+escapePath(p)+q) + `">` + html.EscapeString(p) + `</a>`)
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
	for _, e := range d.Edges {
		from, ok1 := at[e.FromNode]
		to, ok2 := at[e.ToNode]
		if !ok1 || !ok2 {
			continue // a node it names isn't there: nothing to draw it between
		}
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
	b.WriteString("</main></body></html>")
	return b.Bytes()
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
`
