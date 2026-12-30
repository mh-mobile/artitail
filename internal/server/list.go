package server

import (
	"context"
	"net/http"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"

	"artitail/internal/store"
)

// A page of the list: GET /api/artifacts with limit. Narrowed here (the page and the app read 50 at a time, not
// every artifact): by status, project, device, tags and the search text, with what the pickers offer counted over
// all of them. Without limit the route answers as it always has (every artifact): older apps and bots read that.

// listQuery is what a page asks for.
type listQuery struct {
	Status  string   // where the owner has it: "inbox" (neither done nor kept), "kept" or "done"; else all but the done, as apps before 0.108 ask (one kept is on their list still)
	Project string   // "" all, listNone none, else a project (any case)
	Device  string   // "" all, else the device that first published it
	Tags    []string // tags a row has all of
	Q       string   // the search: "#tag", "@device", or text (fields, and files' text: hits)
	After   string   // the cursor: the last row of the page before (listCursor)
	Limit   int
}

// listNone is the project filter for the artifacts without one (a name can't hold a newline, as the page's NONE)
const listNone = "\n"

type facet struct {
	Name string `json:"name"`
	N    int    `json:"n"`
}

// listFacets: what the pickers offer, counted over the artifacts of the status asked for (the project, device,
// tag and search filters left out, so a picker shows what picking another would give). The last four count every status.
type listFacets struct {
	All       int     `json:"all"`
	Projects  []facet `json:"projects"`   // by name; spelled as a person spelled it
	NoProject int     `json:"no_project"` // without a project
	Devices   []facet `json:"devices"`    // most used first
	Tags      []facet `json:"tags"`       // most used first
	Open      int     `json:"open"`       // all but the done, the kept ones too
	Done      int     `json:"done"`
	Kept      int     `json:"kept"`
	// Of the kept, those with a version the owner hasn't seen; to the owner only, as a row's unread
	KeptUnread int `json:"kept_unread,omitempty"`
	// Every place's, whatever the status: what a dialog offers, and what a tag typed in another case is taken as
	AllProjects []facet `json:"all_projects"`
	AllTags     []facet `json:"all_tags"`
}

type listPage struct {
	Rows   []listRow          `json:"artifacts"`
	Next   string             `json:"next,omitempty"` // the cursor for the page after; "" none
	Total  int                `json:"total"`          // rows matching, every page
	Facets listFacets         `json:"facets"`
	Hits   map[string]textHit `json:"hits,omitempty"` // the files' words found, of rows on this page
	// The search didn't read all the files (textHits): what isn't found may be there
	Partial bool `json:"partial,omitempty"`
}

func parseListQuery(r *http.Request) listQuery {
	v := r.URL.Query()
	n, _ := strconv.Atoi(v.Get("limit"))
	return listQuery{Status: v.Get("status"), Project: v.Get("project"), Device: v.Get("device"), Tags: v["tag"],
		Q: strings.TrimSpace(v.Get("q")), After: v.Get("after"), Limit: min(max(n, 1), 200)}
}

// scoped splits the search: "#" looks at tags only, "@" at the device, else the text
func (q listQuery) scoped() (by byte, text string) {
	t := store.Fold(q.Q)
	if t != "" && (t[0] == '#' || t[0] == '@') {
		return t[0], strings.TrimSpace(t[1:])
	}
	return 0, t
}

// textSearch: the files' text is searched too (two characters or more, not a tag or device search)
func (q listQuery) textSearch() bool {
	by, t := q.scoped()
	return by == 0 && len([]rune(t)) >= 2
}

// listCursor names a row's place in the order (newest first; the id between equal times)
func listCursor(m *store.Meta) string { return m.Updated.UTC().Format(time.RFC3339Nano) + " " + m.ID }

func afterCursor(m *store.Meta, c string) bool {
	ts, id, _ := strings.Cut(c, " ")
	t, err := time.Parse(time.RFC3339Nano, ts)
	if err != nil {
		return true // none, or not one: from the start
	}
	return m.Updated.Before(t) || m.Updated.Equal(t) && m.ID > id
}

// kindWords: what a row's kind is called, in both languages, for the search (as the page's kind())
func kindWords(entry string) string {
	switch e := strings.ToLower(path.Ext(entry)); {
	case e == ".html" || e == ".htm":
		return "html"
	case slices.Contains([]string{".mp4", ".mov", ".m4v", ".webm"}, e):
		return "動画 video"
	case store.IsAudio(entry):
		return "音声 audio"
	case e == ".pdf":
		return "pdf"
	case e == ".md" || e == ".markdown":
		return "markdown"
	case e == ".canvas":
		return "ボード board"
	case e == ".ink":
		return "ホワイトボード whiteboard"
	case slices.Contains([]string{".png", ".jpg", ".jpeg", ".gif", ".webp", ".svg", ".heic", ".heif", ".avif"}, e):
		return "画像 image"
	}
	return "ファイル file"
}

// matches: the search in a row's own fields (the files' text is hits')
func (q listQuery) matches(m *store.Meta) bool {
	by, t := q.scoped()
	if t == "" {
		return true
	}
	switch by {
	case '#':
		return slices.ContainsFunc(m.Tags, func(tag string) bool { return strings.Contains(store.Fold(tag), t) })
	case '@':
		return strings.Contains(store.Fold(m.Versions[0].CreatedBy), t)
	}
	return strings.Contains(store.Fold(strings.Join([]string{m.Title, m.Description, strings.Join(m.Tags, " "), kindWords(m.Entry), m.Entry, m.Project}, "\x00")), t)
}

// has: m is where the status asks
func (q listQuery) has(m *store.Meta) bool {
	switch q.Status {
	case "done":
		return m.Done
	case "kept":
		return m.Kept
	case "inbox":
		return !m.Done && !m.Kept
	}
	return !m.Done
}

// inStatus: as asked, but a search finds all (what was finished is still looked for), unless it's of the done or
// the kept ones.
func (q listQuery) inStatus(m *store.Meta) bool {
	return q.has(m) || q.Q != "" && q.Status != "done" && q.Status != "kept"
}

func (q listQuery) narrows(m *store.Meta) bool {
	switch {
	case q.Project == listNone && m.Project != "",
		q.Project != "" && q.Project != listNone && !strings.EqualFold(m.Project, q.Project),
		q.Device != "" && !strings.EqualFold(m.Versions[0].CreatedBy, q.Device):
		return false
	}
	return !slices.ContainsFunc(q.Tags, func(tag string) bool { return !slices.Contains(m.Tags, tag) })
}

// facetsOf counts list (one person's or bot's view, newest first) for the pickers, and for the names offered
func facetsOf(list []*store.Meta, q listQuery) listFacets {
	var f listFacets
	var in []*store.Meta
	for _, m := range list {
		if m.Done {
			f.Done++
		} else {
			f.Open++
		}
		if m.Kept {
			f.Kept++
			if m.Unread() {
				f.KeptUnread++
			}
		}
		if q.has(m) {
			in = append(in, m)
			if m.Project == "" {
				f.NoProject++
			}
		}
	}
	f.All = len(in)
	f.Projects, f.Devices, f.Tags = namesIn(in)
	f.AllProjects, _, f.AllTags = namesIn(list)
	return f
}

// namesIn: the names used in list, and how many of it have each: projects by name, devices and tags most used first
func namesIn(list []*store.Meta) (projects, devices, tags []facet) {
	spelling := map[string]*store.Meta{}
	ps, ds, ts := map[string]int{}, map[string]int{}, map[string]int{}
	for _, m := range list {
		if m.Project != "" {
			k := strings.ToLower(m.Project)
			ps[k]++
			// A person's spelling, if one spelled it: a bot's never takes it over (store's projectSpelling)
			if s := spelling[k]; s == nil || s.Versions[0].Bot && !m.Versions[0].Bot {
				spelling[k] = m
			}
		}
		if d := m.Versions[0].CreatedBy; d != "" {
			ds[d]++
		}
		for _, tag := range m.Tags {
			ts[tag]++
		}
	}
	projects = []facet{}
	for k, n := range ps {
		projects = append(projects, facet{spelling[k].Project, n})
	}
	slices.SortFunc(projects, func(a, b facet) int { return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)) })
	byUse := func(m map[string]int) []facet {
		out := []facet{}
		for k, n := range m {
			out = append(out, facet{k, n})
		}
		slices.SortFunc(out, func(a, b facet) int {
			if a.N != b.N {
				return b.N - a.N
			}
			return strings.Compare(a.Name, b.Name)
		})
		return out
	}
	return projects, byUse(ds), byUse(ts)
}

// pageOf picks q's page of list (newest first), the rows the files' text found (hits) kept too.
func pageOf(s *store.Store, list []*store.Meta, q listQuery, hits map[string]textHit) listPage {
	p := listPage{Rows: []listRow{}, Facets: facetsOf(list, q)}
	var last *store.Meta
	for _, m := range list {
		_, hit := hits[m.ID]
		if !q.inStatus(m) || !q.narrows(m) || !q.matches(m) && !hit {
			continue
		}
		p.Total++
		if !afterCursor(m, q.After) {
			continue
		}
		if len(p.Rows) == q.Limit {
			p.Next = listCursor(last)
			continue
		}
		p.Rows = append(p.Rows, listRowOf(s, m))
		last = m
		if hit {
			if p.Hits == nil {
				p.Hits = map[string]textHit{}
			}
			p.Hits[m.ID] = hits[m.ID]
		}
	}
	return p
}

// listPageFor answers GET /api/artifacts?limit=…; list is the asker's view (visibleTo), newest first.
// ponytail: reads every meta.json on each page (Store.List); an index in memory if thousands make it slow.
func (a *App) listPageFor(ctx context.Context, list []*store.Meta, q listQuery) (listPage, error) {
	slices.SortStableFunc(list, func(x, y *store.Meta) int { // the cursor's order: by time, then id
		if c := y.Updated.Compare(x.Updated); c != 0 {
			return c
		}
		return strings.Compare(x.ID, y.ID)
	})
	var hits map[string]textHit
	var partial bool
	if q.textSearch() {
		var in []*store.Meta
		for _, m := range list {
			if q.inStatus(m) && q.narrows(m) && !q.matches(m) { // only the rows their fields don't already find
				in = append(in, m)
			}
		}
		var err error
		if hits, partial, err = a.textHits(ctx, in, q.Q); err != nil {
			return listPage{}, err
		}
	}
	p := pageOf(a.Store, list, q, hits)
	p.Partial = partial
	return p, nil
}
