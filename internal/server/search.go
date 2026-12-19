package server

import (
	"bytes"
	"context"
	"path"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/net/html"

	"artitail/internal/store"
)

// Full-text search: the text of each artifact's latest version, read at each search.
// ponytail: reads the files every time (a few MB for hundreds of artifacts); an index if it gets slow

// A text hit: the file and the words around the first match.
type textHit struct {
	File string `json:"file"`
	Text string `json:"text"`
}

var searchSem = make(chan struct{}, 2) // two at once: each may read searchMax

const searchFileMax = 8 << 20 // of each file: a page in one file starts with its scripts and pictures, megabytes of them

var searchMax = 256 << 20 // of one search, all files together: past it, the rest isn't read (partial)

var (
	reSpace  = regexp.MustCompile(`\s+`)
	reMdMark = regexp.MustCompile("[*`\\[]+|~~|\\]\\([^)\\s]*\\)") // what Markdown puts inside a sentence: **bold**, `code`, [a link](to)
)

// Tags inside a sentence: what they mark joins the words around it. Any other tag is a space.
var inlineTag = func() map[string]bool {
	m := map[string]bool{}
	for _, t := range strings.Fields("a abbr b bdi bdo cite code data del dfn em font i ins kbd mark q rp rt ruby s samp small span strong sub sup time tt u var wbr") {
		m[t] = true
	}
	return m
}()

// pageWords is the words of an HTML page as they are read: not its scripts and styles (one cut short neither),
// nor a ruby's reading, which would split the word it is over.
func pageWords(b []byte) string {
	var s strings.Builder
	z := html.NewTokenizer(bytes.NewReader(b))
	in := "" // the tag just opened
	for {
		switch tt := z.Next(); tt {
		case html.ErrorToken:
			return s.String()
		case html.TextToken:
			if in != "script" && in != "style" && in != "rt" && in != "rp" {
				s.Write(z.Text())
			}
		case html.StartTagToken, html.SelfClosingTagToken, html.EndTagToken:
			name, _ := z.TagName()
			in = string(name)
			if !inlineTag[in] {
				s.WriteByte(' ')
			}
			if tt == html.EndTagToken {
				in = ""
			}
		}
	}
}

// queryRE finds q in any case. Japanese and Chinese have no spaces between words: a line broken in the source
// puts one there, so it is let through.
func queryRE(q string) *regexp.Regexp {
	var s strings.Builder
	var last rune
	cjk := func(r rune) bool { return unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana) || r == 'ー' }
	for _, r := range reSpace.ReplaceAllString(q, " ") {
		if cjk(last) && cjk(r) {
			s.WriteString(" ?")
		}
		s.WriteString(regexp.QuoteMeta(string(r)))
		last = r
	}
	return regexp.MustCompile("(?i)" + s.String())
}

// searched: the files a search reads, by name: pages (their text, not their markup) and what Ask reads.
func searched(p string) bool {
	ext := strings.ToLower(path.Ext(p))
	return ext == ".html" || ext == ".htm" || askTextFile(p)
}

// searchQueryMax: a longer q isn't looked for in files (only in the list's fields). The match costs about the
// length of q times the text read: a long one would hold a searchSem slot for minutes.
const searchQueryMax = 100

// textHits finds q (any case, two to searchQueryMax characters) in the latest version of each of list. partial:
// not all was read (searchMax, searchFileMax). An error: ctx ended.
func (a *App) textHits(ctx context.Context, list []*store.Meta, q string) (hits map[string]textHit, partial bool, err error) {
	hits = map[string]textHit{}
	q = strings.TrimSpace(q)
	if n := utf8.RuneCountInString(q); n < 2 || n > searchQueryMax {
		return hits, false, nil
	}
	re := queryRE(q)
	select {
	case searchSem <- struct{}{}:
	case <-ctx.Done():
		return nil, false, ctx.Err()
	}
	defer func() { <-searchSem }()
	left := searchMax
	for _, m := range list {
		for _, f := range m.Files {
			if err := ctx.Err(); err != nil {
				return nil, false, err
			}
			if !searched(f) {
				continue
			}
			if left <= 0 {
				return hits, true, nil
			}
			b, cut, ok := a.readOther(m.ID, m.Version, f, min(searchFileMax, left))
			if !ok {
				continue
			}
			left -= len(b)
			s := string(b)
			ext := strings.ToLower(path.Ext(f))
			if ext == ".html" || ext == ".htm" {
				s = pageWords(b)
			}
			s = reSpace.ReplaceAllString(s, " ")
			at := re.FindStringIndex(s)
			if at == nil && (ext == ".md" || ext == ".markdown" || ext == ".mdx") {
				s = reMdMark.ReplaceAllString(s, "") // as it is read; first as written, for what has a mark in it
				at = re.FindStringIndex(s)
			}
			if at != nil {
				hits[m.ID] = textHit{File: f, Text: around(s, at[0], at[1])}
				break
			}
			partial = partial || cut
		}
	}
	return hits, partial, nil
}

// around is s[i:j] with some words each side.
func around(s string, i, j int) string {
	before, after := []rune(s[:i]), []rune(s[j:])
	pre, post := "", ""
	if len(before) > 12 { // few: a narrow row shows the match
		before, pre = before[len(before)-12:], "…"
	}
	if len(after) > 80 {
		after, post = after[:80], "…"
	}
	return strings.TrimSpace(pre + string(before) + s[i:j] + string(after) + post)
}
