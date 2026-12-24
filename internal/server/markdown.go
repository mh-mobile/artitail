package server

import (
	"bytes"
	"context"
	_ "embed"
	"errors"
	"fmt"
	"html"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path"
	"runtime/debug"
	"runtime/metrics"
	"strings"
	"sync"
	"time"
	"unicode"

	"artitail/internal/store"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	east "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

// ponytail: rendered on every request, no cache; cache per version if it shows up in profiles.
const mdMax = 2 << 20 // of a file shown rendered or as source

// goldmark takes time quadratic (or worse) in some inputs: a crafted 128 KB file runs for 20 s, 2 MB for hours,
// and a goroutine can't be stopped. Others take memory: goldmark pads every table row to its header's columns,
// so 44 KB made 20 million cells, 4 GB in the renderer and 200 MB of HTML. So each render runs in a child
// process (this program: see init), bounded in memory, stopped after mdWait, its HTML read up to mdOutMax. A
// file it fails (too slow, too large, a crash) is shown as source, then and for mdRetry.
var (
	mdSlot   = make(chan struct{}, 2) // renders at once
	mdPublic = make(chan struct{}, 2) // those for the share links' readers: theirs can't keep the owner's waiting
	mdWait   = 5 * time.Second        // for a slot, then for the render
	mdSlow   sync.Map                 // files (by path on disk) a render failed → when that was seen
	mdRetry  = 10 * time.Minute       // then one is tried again: a busy Mac can make an ordinary file slow once
	mdChild  = os.Executable          // the program renders run in
	mdOutMax = 16 << 20               // a render's HTML (2 MB of Markdown makes a few MB)
)

const (
	mdChildEnv = "ARTITAIL_RENDER_MARKDOWN"
	mdMemMax   = 512 << 20 // a render child's heap
	mdMaxCells = 500_000   // table cells in one file (an iPhone struggles long before)
)

// A render child: Markdown on stdin, its HTML on stdout. Before main, so nothing of the server starts.
func init() {
	if os.Getenv(mdChildEnv) != "1" {
		return
	}
	// The GC works to stay under half of mdMemMax; past all of it, the render stops.
	debug.SetMemoryLimit(mdMemMax / 2)
	go func() {
		heap := []metrics.Sample{{Name: "/memory/classes/heap/objects:bytes"}}
		for range time.Tick(10 * time.Millisecond) {
			if metrics.Read(heap); heap[0].Value.Uint64() > mdMemMax {
				os.Exit(1)
			}
		}
	}()
	src, err := io.ReadAll(os.Stdin)
	if err == nil {
		doc := md.Parser().Parse(text.NewReader(src), parser.WithContext(parser.NewContext(parser.WithIDs(headingIDs{}))))
		if tableCells(doc) > mdMaxCells {
			os.Exit(1)
		}
		err = md.Renderer().Render(os.Stdout, src, doc)
	}
	if err != nil {
		os.Exit(1)
	}
	os.Exit(0)
}

func tableCells(doc ast.Node) (n int) {
	ast.Walk(doc, func(c ast.Node, entering bool) (ast.WalkStatus, error) {
		if entering && c.Kind() == east.KindTableCell {
			n++
		}
		return ast.WalkContinue, nil
	})
	return n
}

// renderBounded renders f as a page (mdPage); ok is false when the source is to be shown instead. f is read
// only once a slot is free: requests waiting for one don't each hold a file of up to mdMax. One whose reader
// went away (ctx) stops, and isn't taken for a slow file.
func renderBounded(ctx context.Context, f *os.File, title, assets string) (out []byte, diagram, ok bool) {
	key, slot := f.Name(), mdSlot
	slowly := func(key string) bool {
		at, slow := mdSlow.Load(key)
		return slow && time.Since(at.(time.Time)) < mdRetry
	}
	if slowly(key) {
		return nil, false, false
	}
	if isPublic(ctx) { // slow under the load of a link's readers: slow for them alone
		if key, slot = "public "+key, mdPublic; slowly(key) {
			return nil, false, false
		}
	}
	select {
	case slot <- struct{}{}:
		defer func() { <-slot }()
	case <-time.After(mdWait): // others are taking long: this one shows its source this time
		return nil, false, false
	case <-ctx.Done():
		return nil, false, false
	}
	src, err := io.ReadAll(f)
	if err != nil {
		return nil, false, false
	}
	gone := ctx
	ctx, cancel := context.WithTimeout(ctx, mdWait)
	defer cancel()
	exe, err := mdChild()
	body := &capWriter{max: mdOutMax}
	if err == nil {
		cmd := exec.CommandContext(ctx, exe)
		cmd.Env = []string{mdChildEnv + "=1"}
		cmd.Stdin = bytes.NewReader(src)
		cmd.Stdout = body // past mdOutMax, the child's next write fails (SIGPIPE)
		if err = cmd.Start(); err == nil {
			if err = cmd.Wait(); err != nil {
				if gone.Err() != nil {
					return nil, false, false // the reader went away: not the file's doing
				}
				if ctx.Err() == nil {
					log.Printf("markdown %q: %q", key, err) // quoted: the path ends in a name the publisher chose
				}
				slow(key)
				return nil, false, false
			}
		}
	}
	if err != nil {
		log.Printf("markdown %q: %q", key, err)
		return nil, false, false // it couldn't start (this program replaced by an upgrade, say): the source
	}
	out, diagram = mdPage(body.b, title, assets)
	return out, diagram, true
}

// slow notes a file a render failed, and forgets those past mdRetry (the map would grow with every file that
// ever failed, in a service that runs for months).
func slow(key string) {
	now := time.Now()
	mdSlow.Range(func(k, at any) bool {
		if now.Sub(at.(time.Time)) >= mdRetry {
			mdSlow.Delete(k)
		}
		return true
	})
	mdSlow.Store(key, now)
}

// capWriter keeps what is written, and fails a write that would take it past max bytes.
type capWriter struct {
	b   []byte
	max int
}

func (w *capWriter) Write(p []byte) (int, error) {
	if len(w.b)+len(p) > w.max {
		return 0, errors.New("too large")
	}
	w.b = append(w.b, p...)
	return len(p), nil
}

func isMarkdown(name string) bool {
	e := strings.ToLower(path.Ext(name))
	return e == ".md" || e == ".markdown"
}

// No html.WithUnsafe: raw HTML in the source is dropped and javascript: URLs are blanked.
// Headings have ids (headingIDs, given by linkFix), so a list of contents works; no footnotes.
var md = goldmark.New(
	goldmark.WithExtensions(extension.GFM),
	goldmark.WithParserOptions(parser.WithASTTransformers(util.Prioritized(linkFix{}, 100))),
)

// headingIDs makes heading ids as GitHub does, so contents written for it ([概要](#概要)) work: lowercase, a space
// becomes "-", other punctuation and symbols go, letters of any script stay; a repeat gets -1, -2…
// (goldmark's own keep ASCII only: every Japanese heading would be "heading").
type headingIDs map[string]int // id → times taken; for a base id, also how many repeats it has had

func (s headingIDs) Generate(v []byte, _ ast.NodeKind) []byte {
	base := strings.Map(func(r rune) rune {
		switch {
		case r == ' ':
			return '-'
		case r == '-' || r == '_' || unicode.IsLetter(r) || unicode.IsNumber(r) || unicode.IsMark(r):
			return unicode.ToLower(r)
		}
		return -1
	}, strings.TrimSpace(string(v)))
	id := base
	for s[id] > 0 {
		s[base]++
		id = fmt.Sprintf("%s-%d", base, s[base]-1)
	}
	s[id]++
	return []byte(id)
}

func (s headingIDs) Put(v []byte) { s[string(v)]++ }

// linkFix opens absolute links in a new tab and points relative .md links at their rendered view. It also gives
// headings their ids, from the text a reader sees (goldmark's own come from the source line: a heading that is
// a link got "setuphttpsexamplecomsetup").
type linkFix struct{}

func (linkFix) Transform(doc *ast.Document, r text.Reader, pc parser.Context) {
	ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		switch l := n.(type) {
		case *ast.Heading:
			l.SetAttributeString("id", pc.IDs().Generate([]byte(headingText(l, r.Source())), ast.KindHeading))
		case *ast.AutoLink:
			l.SetAttributeString("target", "_blank")
		case *ast.Link:
			dest := string(l.Destination)
			u, err := url.Parse(dest)
			if err != nil {
				break
			}
			if u.Scheme != "" || u.Host != "" {
				l.SetAttributeString("target", "_blank")
			} else if (isMarkdown(u.Path) || store.IsBoard(u.Path) || store.IsInk(u.Path)) && u.RawQuery == "" {
				u.RawQuery = "render"
				l.Destination = []byte(u.String())
			}
		}
		return ast.WalkContinue, nil
	})
}

// headingText is a heading's text as shown: a link's text without its URL, entities and escapes resolved,
// no images or raw HTML.
func headingText(h ast.Node, src []byte) string {
	var b bytes.Buffer
	ast.Walk(h, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		switch t := n.(type) {
		case *ast.Text:
			v := t.Value(src)
			if !t.IsRaw() { // a code span's text is raw: shown as typed
				v = util.ResolveNumericReferences(util.ResolveEntityNames(util.UnescapePunctuations(v)))
			}
			b.Write(v)
			if t.SoftLineBreak() {
				b.WriteByte('\n')
			}
		case *ast.AutoLink:
			b.Write(t.Label(src))
		case *ast.Image, *ast.RawHTML:
			return ast.WalkSkipChildren, nil
		}
		return ast.WalkContinue, nil
	})
	return b.String()
}

// Mermaid runs client-side from these two files on the files origin (/_/), only on pages that have a diagram.
const mermaidJS = "mermaid-12.3.0.min.js" // versioned name: served immutable; bump both together

//go:embed ui/vendor/mermaid-12.3.0.min.js.gz
var mermaidGz []byte

//go:embed ui/mermaid-init.js
var mermaidInit []byte

// keysJS: ⌥E / ⌥U in an artifact's page told to the viewer around it, on pages it asks for with ?keys (keysTag).
//
//go:embed ui/keys.js
var keysJS []byte

// keysTag is the script tag of keysJS, on a page of the owner's viewer (?keys), not a share link's.
func keysTag(r *http.Request, origin string, public bool) string {
	if _, ok := r.URL.Query()["keys"]; !ok || public || origin == "" {
		return ""
	}
	return `<script src="` + origin + `/_/keys.js"></script>`
}

// mdPage makes the page of a render's HTML, and says whether it loads the mermaid scripts.
// assets is the files-origin URL prefix for them, ending in "/_/".
func mdPage(body []byte, title, assets string) ([]byte, bool) {
	var b bytes.Buffer
	b.WriteString(`<!doctype html><html lang="` + pageLang(title+string(body)) + `"><head><meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1"><meta name="color-scheme" content="light dark">
<title>` + html.EscapeString(title) + `</title><style>` + mdCSS + `</style></head><body><main>`)
	b.Write(body)
	b.WriteString("</main>")
	// Can't be forged: raw HTML is dropped and text is escaped, so only a ```mermaid fence yields this.
	diagram := bytes.Contains(body, []byte(`<code class="language-mermaid">`))
	if diagram {
		// defer: run after parsing; mermaid.run() during "loading" finds nothing to draw.
		b.WriteString(`<script defer src="` + assets + mermaidJS + `"></script><script defer src="` + assets + `mermaid-init.js"></script>`)
	}
	b.WriteString("</body></html>")
	return b.Bytes(), diagram
}

// pageLang is the lang of a page drawn here, for the voice a screen reader reads it in: ja when its text has kana
// or kanji, else en.
func pageLang(text string) string {
	if strings.ContainsFunc(text, func(r rune) bool { return unicode.In(r, unicode.Hiragana, unicode.Katakana, unicode.Han) }) {
		return "ja"
	}
	return "en"
}

const mdCSS = `
:root { --fg:#1d1d1f; --muted:#6e6e73; --bg:#fff; --fill:#f2f2f5; --line:#e3e3e8; --link:#0a66d8; }
@media (prefers-color-scheme: dark) { :root { --fg:#f2f2f4; --muted:#9a9aa1; --bg:#1c1c1f; --fill:#2a2a2e; --line:#38383d; --link:#6aa8ff; } }
html { -webkit-text-size-adjust:100%; }
body { margin:0; background:var(--bg); color:var(--fg); font:16px/1.7 -apple-system, BlinkMacSystemFont, "Hiragino Sans", "Segoe UI", sans-serif; }
main { max-width:760px; margin:0 auto; padding:24px 20px 48px; overflow-wrap:anywhere; }
h1, h2, h3, h4 { line-height:1.3; margin:1.6em 0 .6em; }
h1 { font-size:1.9em; margin-top:.4em; } h2 { font-size:1.45em; padding-bottom:.3em; border-bottom:1px solid var(--line); } h3 { font-size:1.2em; }
a { color:var(--link); }
img { max-width:100%; height:auto; border-radius:8px; }
code { font:.88em ui-monospace, SFMono-Regular, Menlo, monospace; background:var(--fill); padding:.15em .4em; border-radius:5px; }
pre { background:var(--fill); padding:14px 16px; border-radius:10px; overflow-x:auto; line-height:1.5; }
pre code { background:none; padding:0; }
blockquote { margin:1em 0; padding:.2em 1em; color:var(--muted); border-left:3px solid var(--line); }
table { display:block; overflow-x:auto; border-collapse:collapse; margin:1em 0; }
th, td { border:1px solid var(--line); padding:6px 12px; text-align:left; } th { background:var(--fill); }
hr { border:0; border-top:1px solid var(--line); margin:2em 0; }
.mermaid { margin:1.2em 0; overflow-x:auto; text-align:center; }
li > input[type=checkbox] { margin:0 .4em 0 -1.3em; }
ul:has(> li > input[type=checkbox]) { list-style:none; }
`

// serveMarkdown sends a .md file as a script-free HTML page. public: a share link's, which the internet reads.
func serveMarkdown(w http.ResponseWriter, r *http.Request, f *os.File, title, origin string, public bool) {
	out, diagram, ok := renderBounded(r.Context(), f, title, origin+"/_/")
	if !ok {
		if _, err := f.Seek(0, io.SeekStart); err != nil {
			http.Error(w, words{"この Markdown を表示できませんでした", "Couldn't show this Markdown"}.in(r), http.StatusInternalServerError)
			return
		}
		serveSource(w, f, title) // read now, and sent at once: not held while waiting for a slot
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	// No scripts, except our own: mermaid's when the page has a diagram, keys.js on the owner's viewer (keysTag).
	// Origins named explicitly ('self' may not match from a sandboxed, opaque origin).
	sandbox, scripts := "sandbox allow-popups allow-popups-to-escape-sandbox", ""
	if tag := keysTag(r, origin, public); diagram || tag != "" {
		out = append(out, tag...)
		sandbox, scripts = "sandbox allow-scripts allow-popups allow-popups-to-escape-sandbox", "; script-src "+origin+"/_/"
	}
	// Images from other sites too, but not on a share link's page: each image's site would learn who opened
	// the link, and when.
	img := origin + " data: https:"
	if public {
		img = origin + " data:"
	}
	w.Header().Set("Content-Security-Policy", sandbox+"; default-src 'none'"+scripts+"; style-src 'unsafe-inline'; img-src "+img)
	w.Write(out)
}

// serveAsset serves the mermaid scripts used by rendered Markdown.
func serveAsset(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	switch strings.TrimPrefix(r.URL.Path, "/_/") {
	case mermaidJS:
		w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		w.Header().Set("Content-Encoding", "gzip") // every browser accepts gzip; ~1.5MB instead of 5.5MB
		w.Write(mermaidGz)
	case "mermaid-init.js", "keys.js":
		w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		w.Write(map[string][]byte{"mermaid-init.js": mermaidInit, "keys.js": keysJS}[strings.TrimPrefix(r.URL.Path, "/_/")])
	default:
		http.NotFound(w, r)
	}
}
