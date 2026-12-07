package server

import (
	"context"
	"html"
	"path"
	"regexp"
	"strings"
	"unicode/utf8"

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

const searchFileMax = 512 << 10 // of each file

var searchMax = 256 << 20 // of one search, all files together: past it, the rest isn't read (partial)

var (
	reScriptAll = regexp.MustCompile(`(?is)<script\b.*?</script>`)
	reStyleAll  = regexp.MustCompile(`(?is)<style\b.*?</style>`)
	reTag       = regexp.MustCompile(`<[^>]*>`)
	reSpace     = regexp.MustCompile(`\s+`)
)

// searched: the files a search reads, by name: pages (their text, not their markup) and what Ask reads.
func searched(p string) bool {
	ext := strings.ToLower(path.Ext(p))
	return ext == ".html" || ext == ".htm" || askTextFile(p)
}

// searchQueryMax: a longer q isn't looked for in files (only in the list's fields). The match costs about the
// length of q times the text read: a long one would hold a searchSem slot for minutes.
const searchQueryMax = 100

// textHits finds q (any case, two to searchQueryMax characters) in the latest version of each of list. partial:
// not all was read (searchMax). An error: ctx ended.
func (a *App) textHits(ctx context.Context, list []*store.Meta, q string) (hits map[string]textHit, partial bool, err error) {
	hits = map[string]textHit{}
	q = strings.TrimSpace(q)
	if n := utf8.RuneCountInString(q); n < 2 || n > searchQueryMax {
		return hits, false, nil
	}
	re := regexp.MustCompile("(?i)" + regexp.QuoteMeta(q))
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
			b, _, ok := a.readOther(m.ID, m.Version, f, min(searchFileMax, left))
			if !ok {
				continue
			}
			left -= len(b)
			s := string(b)
			if ext := strings.ToLower(path.Ext(f)); ext == ".html" || ext == ".htm" {
				s = html.UnescapeString(reTag.ReplaceAllString(reStyleAll.ReplaceAllString(reScriptAll.ReplaceAllString(s, " "), " "), " "))
			}
			s = reSpace.ReplaceAllString(s, " ")
			if at := re.FindStringIndex(s); at != nil {
				hits[m.ID] = textHit{File: f, Text: around(s, at[0], at[1])}
				break
			}
		}
	}
	return hits, false, nil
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
