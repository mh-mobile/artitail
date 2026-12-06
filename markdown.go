package main

import (
	"bytes"
	_ "embed"
	"errors"
	"html"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"path"
	"strings"
	"sync"
	"time"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

// ponytail: rendered on every request, no cache; cache per version if it shows up in profiles.
const mdMax = 2 << 20 // of a file shown rendered or as source

// goldmark takes time quadratic in some inputs: a crafted 2 MB file runs for many minutes, and can't be stopped.
// So one render runs at a time, and a file that isn't done in mdWait is shown as source, then and from then on.
var (
	mdSlot = make(chan struct{}, 1)
	mdWait = 5 * time.Second
	mdSlow sync.Map // files (by path on disk) too slow to render
)

// renderBounded renders src as renderMarkdown does; ok is false when the source is to be shown instead.
func renderBounded(key string, src []byte, title, assets string) (out []byte, diagram, ok bool, err error) {
	if _, slow := mdSlow.Load(key); slow {
		return nil, false, false, nil
	}
	timeout := time.After(mdWait)
	select {
	case mdSlot <- struct{}{}:
	case <-timeout: // another render is taking long: this one shows its source this time
		return nil, false, false, nil
	}
	type result struct {
		out     []byte
		diagram bool
		err     error
	}
	done := make(chan result, 1)
	go func() {
		defer func() { <-mdSlot }() // when it's done, however long it takes
		defer func() {
			// A bug in goldmark must not stop the server: net/http recovers its own goroutines, not this one
			if p := recover(); p != nil {
				log.Printf("markdown %s: panic: %v", key, p)
				done <- result{err: errors.New("render panicked")}
			}
		}()
		out, diagram, err := renderMarkdown(src, title, assets)
		done <- result{out, diagram, err}
	}()
	select {
	case r := <-done:
		return r.out, r.diagram, true, r.err
	case <-timeout:
		mdSlow.Store(key, true)
		return nil, false, false, nil
	}
}

func isMarkdown(name string) bool {
	e := strings.ToLower(path.Ext(name))
	return e == ".md" || e == ".markdown"
}

// No html.WithUnsafe: raw HTML in the source is dropped and javascript: URLs are blanked.
// No heading IDs or footnotes, so there are no in-page anchors to break.
var md = goldmark.New(
	goldmark.WithExtensions(extension.GFM),
	goldmark.WithParserOptions(parser.WithASTTransformers(util.Prioritized(linkFix{}, 100))),
)

// linkFix opens absolute links in a new tab and points relative .md links at their rendered view.
type linkFix struct{}

func (linkFix) Transform(doc *ast.Document, _ text.Reader, _ parser.Context) {
	ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		switch l := n.(type) {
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
			} else if isMarkdown(u.Path) && u.RawQuery == "" {
				u.RawQuery = "render"
				l.Destination = []byte(u.String())
			}
		}
		return ast.WalkContinue, nil
	})
}

// Mermaid runs client-side from these two files on the files origin (/_/), only on pages that have a diagram.
const mermaidJS = "mermaid-12.3.0.min.js" // versioned name: served immutable; bump both together

//go:embed ui/vendor/mermaid-12.3.0.min.js.gz
var mermaidGz []byte

//go:embed ui/mermaid-init.js
var mermaidInit []byte

// renderMarkdown returns the page and whether it loads the mermaid scripts.
// assets is the files-origin URL prefix for them, ending in "/_/".
func renderMarkdown(src []byte, title, assets string) ([]byte, bool, error) {
	var b bytes.Buffer
	b.WriteString(`<!doctype html><html lang="ja"><head><meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1"><meta name="color-scheme" content="light dark">
<title>` + html.EscapeString(title) + `</title><style>` + mdCSS + `</style></head><body><main>`)
	if err := md.Convert(src, &b); err != nil {
		return nil, false, err
	}
	b.WriteString("</main>")
	// Can't be forged: raw HTML is dropped and text is escaped, so only a ```mermaid fence yields this.
	diagram := bytes.Contains(b.Bytes(), []byte(`<code class="language-mermaid">`))
	if diagram {
		// defer: run after parsing; mermaid.run() during "loading" finds nothing to draw.
		b.WriteString(`<script defer src="` + assets + mermaidJS + `"></script><script defer src="` + assets + `mermaid-init.js"></script>`)
	}
	b.WriteString("</body></html>")
	return b.Bytes(), diagram, nil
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

// serveMarkdown sends a .md file as a script-free HTML page.
func serveMarkdown(w http.ResponseWriter, f *os.File, title, origin string) {
	src, err := io.ReadAll(f)
	var out []byte
	var diagram, ok bool
	if err == nil {
		if out, diagram, ok, err = renderBounded(f.Name(), src, title, origin+"/_/"); !ok && err == nil {
			serveSource(w, bytes.NewReader(src), title)
			return
		}
	}
	if err != nil {
		http.Error(w, "この Markdown を表示できませんでした", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	// No scripts, except our own mermaid files when the page has a diagram.
	// Origins named explicitly ('self' may not match from a sandboxed, opaque origin).
	sandbox, scripts := "sandbox allow-popups allow-popups-to-escape-sandbox", ""
	if diagram {
		sandbox, scripts = "sandbox allow-scripts allow-popups allow-popups-to-escape-sandbox", "; script-src "+origin+"/_/"
	}
	w.Header().Set("Content-Security-Policy", sandbox+"; default-src 'none'"+scripts+"; style-src 'unsafe-inline'; img-src "+origin+" data: https:")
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
	case "mermaid-init.js":
		w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		w.Write(mermaidInit)
	default:
		http.NotFound(w, r)
	}
}
