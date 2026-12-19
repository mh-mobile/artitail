package server

import (
	"bytes"
	"context"
	"io"
	"path"
	"regexp"
	"strings"
	"time"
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

// Of each file, searchFileMax is read (a page in one file can start with megabytes of scripts and pictures), and of
// all the files together searchMax: past it, the rest isn't read (partial). What is read past a file's first
// searchFirst counts for searchLong instead, so a few long files don't keep the others from being read.
const searchFirst, searchFileMax = 512 << 10, 8 << 20

var searchMax, searchLong = 256 << 20, 256 << 20

// How long one reading of a page, and one search, take at most: a page can be made slow to read (a tag of a million
// attributes), and only two searches run at once. What is left is said not to be read (partial).
var searchPageTime, searchTime = time.Second, 20 * time.Second

var reSpace = regexp.MustCompile(`\s+`)

func tagSet(s string) map[string]bool {
	m := map[string]bool{}
	for _, t := range strings.Fields(s) {
		m[t] = true
	}
	return m
}

var (
	inlineTag = tagSet("a abbr b bdi bdo cite code data del dfn em font i ins kbd mark q rp rt ruby s samp small span strong sub sup time tt u var wbr") // inside a sentence
	unseenTag = tagSet("script style iframe noembed noframes noscript")                                                                                  // what is in them isn't read on the page
)

// pageWords is the words of an HTML page as they are read. joined: the tags inside a sentence join what is around
// them (Tail<b>scale</b>) and a ruby's reading is left out, as it would split its word; else they are spaces, as
// between two links or labels. Once ctx ends, what was read till then.
func pageWords(ctx context.Context, b []byte, joined bool) string {
	var s strings.Builder
	z := html.NewTokenizer(bytes.NewReader(b))
	in, foreign := "", 0 // the tag just opened; how deep in SVG or MathML, where <style/> is closed at once
	for ctx.Err() == nil {
		switch tt := z.Next(); tt {
		case html.ErrorToken:
			return s.String()
		case html.TextToken:
			if !unseenTag[in] && !(joined && (in == "rt" || in == "rp")) {
				s.Write(z.Text())
			}
		case html.StartTagToken, html.SelfClosingTagToken, html.EndTagToken:
			name, _ := z.TagName()
			in = string(name)
			if !joined || !inlineTag[in] {
				s.WriteByte(' ')
			}
			switch root := in == "svg" || in == "math"; {
			case tt == html.EndTagToken:
				if root && foreign > 0 {
					foreign--
				}
				in = ""
			case tt == html.SelfClosingTagToken && (foreign > 0 || root):
				z.NextIsNotRawText()
				in = ""
			case root:
				foreign++
			}
		}
	}
	return s.String()
}

// mdWords is Markdown without the marks inside its sentences: **bold**, _em_, `code`, [a link](to), [one][ref].
// One pass, and a link's end is looked for no further than mdLinkMax: a file made to be slow isn't.
func mdWords(s string) string {
	const mdLinkMax = 500
	word := func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }
	var out strings.Builder
	for i := 0; i < len(s); i++ {
		switch c := s[i]; c {
		case '*', '`', '[':
		case '~', '_':
			j := i
			for j < len(s) && s[j] == c {
				j++
			}
			before, _ := utf8.DecodeLastRuneInString(s[:i])
			after, _ := utf8.DecodeRuneInString(s[j:])
			if c == '~' && j-i != 2 || c == '_' && word(before) && word(after) { // ~/x, snake_case
				out.WriteString(s[i:j])
			}
			i = j - 1
		case ']':
			if i+1 == len(s) || s[i+1] != '(' && s[i+1] != '[' {
				continue
			}
			open, depth := s[i+1], 0
			for j := i + 1; j < min(len(s), i+mdLinkMax); j++ {
				if s[j] == open {
					depth++
				} else if open == '(' && s[j] == ')' || open == '[' && s[j] == ']' {
					if depth--; depth == 0 {
						i = j
						break
					}
				}
			}
		default:
			out.WriteByte(c)
		}
	}
	return out.String()
}

// readings are the ways to read a file's text, each tried when the ones before it don't have what is looked for.
func readings(file string, b []byte) []func(context.Context) string {
	raw := func(context.Context) string { return string(b) }
	switch strings.ToLower(path.Ext(file)) {
	case ".html", ".htm":
		return []func(context.Context) string{
			func(ctx context.Context) string { return pageWords(ctx, b, true) },
			func(ctx context.Context) string { return pageWords(ctx, b, false) }}
	case ".md", ".markdown", ".mdx": // as written first, for what has a mark in it
		return []func(context.Context) string{raw, func(context.Context) string { return mdWords(string(b)) }}
	}
	return []func(context.Context) string{raw}
}

// queryRE finds q in any case. Japanese and Chinese have no spaces between words: a line broken in the source
// puts one there, so it is let through.
func queryRE(q string) *regexp.Regexp {
	var s strings.Builder
	last := ' '
	cjk := func(r rune) bool { // their punctuation too
		return unicode.Is(unicode.Han, r) || r >= 0x3000 && r <= 0x30FF || r >= 0xFF00 && r <= 0xFFEF
	}
	for _, r := range reSpace.ReplaceAllString(q, " ") {
		if last != ' ' && r != ' ' && (cjk(last) || cjk(r)) {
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
// not all was read (searchMax, searchFileMax, searchTime). An error: ctx ended.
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
	left, long, until := searchMax, searchLong, time.Now().Add(searchTime)
	for _, m := range list {
		for _, f := range m.Files {
			if err := ctx.Err(); err != nil {
				return nil, false, err
			}
			if !searched(f) {
				continue
			}
			if left <= 0 || time.Now().After(until) {
				return hits, true, nil
			}
			b, cut, ok := a.readSearched(m, f, min(searchFileMax, searchFirst+long))
			if !ok {
				continue
			}
			left -= min(len(b), searchFirst)
			long -= max(len(b)-searchFirst, 0)
			found := false
			for _, read := range readings(f, b) {
				slow, done := context.WithTimeout(ctx, searchPageTime)
				s := reSpace.ReplaceAllString(read(slow), " ")
				cut = cut || slow.Err() != nil
				done()
				if at := re.FindStringIndex(s); at != nil {
					hits[m.ID], found = textHit{File: f, Text: around(s, at[0], at[1])}, true
					break
				}
			}
			if found {
				break
			}
			partial = partial || cut
		}
	}
	return hits, partial, nil
}

// readSearched reads up to n bytes of a file of m's latest version, cut when there is more; not ok: gone, or a
// binary one (a NUL near its start). A bad byte in a text is left out, not the whole text.
func (a *App) readSearched(m *store.Meta, file string, n int) (b []byte, cut, ok bool) {
	f, err := a.Store.Open(m.ID, m.Version, file)
	if err != nil {
		return nil, false, false
	}
	defer f.Close()
	if b, err = io.ReadAll(io.LimitReader(f, int64(n)+1)); err != nil || bytes.IndexByte(b[:min(len(b), searchFirst)], 0) >= 0 {
		return nil, false, false
	}
	cut = len(b) > n
	return bytes.ToValidUTF8(b[:min(len(b), n)], nil), cut, true
}

// around is s[i:j] with some words each side.
func around(s string, i, j int) string {
	// Only what can be shown, not all of a long text
	before, after := []rune(strings.ToValidUTF8(s[max(0, i-13*utf8.UTFMax):i], "")), []rune(strings.ToValidUTF8(s[j:min(len(s), j+81*utf8.UTFMax)], ""))
	pre, post := "", ""
	if len(before) > 12 { // few: a narrow row shows the match
		before, pre = before[len(before)-12:], "…"
	}
	if len(after) > 80 {
		after, post = after[:80], "…"
	}
	return strings.TrimSpace(pre + string(before) + s[i:j] + string(after) + post)
}
