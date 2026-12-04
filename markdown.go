package main

import (
	"bytes"
	"html"
	"net/url"
	"path"
	"strings"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

// ponytail: rendered on every request, no cache. mdMax bounds the cost; cache per version if it shows up in profiles.
const mdMax = 2 << 20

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

func renderMarkdown(src []byte, title string) ([]byte, error) {
	var b bytes.Buffer
	b.WriteString(`<!doctype html><html lang="ja"><head><meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1"><meta name="color-scheme" content="light dark">
<title>` + html.EscapeString(title) + `</title><style>` + mdCSS + `</style></head><body><main>`)
	if err := md.Convert(src, &b); err != nil {
		return nil, err
	}
	b.WriteString("</main></body></html>")
	return b.Bytes(), nil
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
li > input[type=checkbox] { margin:0 .4em 0 -1.3em; }
ul:has(> li > input[type=checkbox]) { list-style:none; }
`
