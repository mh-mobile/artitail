package server

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"mime"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"artitail/internal/store"
)

var uploadMax int64 = 8 << 30 // one upload (a long video fits)

// ponytail: a few uploads at once, each checked against the free space as it starts; one of unknown length can
// still write up to uploadMax past store.DiskSpare (each of them). Check the free space while writing if that bites.
var uploadSem = make(chan struct{}, 2)

// A small one (a board saved, a page) has turns of its own: not behind two videos that take an hour
var smallSem = make(chan struct{}, 4)

const smallUpload = 8 << 20

// Bots, all together, upload one at a time: they hold at most one of those slots, and less in one.
var botUploadSem = make(chan struct{}, 1)

var botUploadMax int64 = 1 << 30

var uploadBusy = words{"ほかの送信が終わっていません。少し待ってから、もう一度送ってください", "Another upload hasn't finished. Wait a little, then send it again"}

// How long an upload waits for its turn before it's told to try again (a person or an agent's curl would
// otherwise wait, silently, behind uploads that take minutes or stopped sending)
var uploadWait = 10 * time.Second

var errDiskFull = words(store.ErrDiskFull)

// upload accepts multipart: fields id, title, description, tags (comma separated), project (new artifacts only), entry;
// any file part is stored under its filename, which may include directories; another field is an error
// (curl -F "file=@logo.png;filename=assets/logo.png").
// Uploads come from anyone on the tailnet: bounded in size, in number at once, in time without sending, and by the
// disk's free space.
func (a *App) upload(w http.ResponseWriter, r *http.Request) {
	most := uploadMax
	if _, bot := a.device(r); bot {
		if !turn(botUploadSem, uploadBusy, w, r) {
			return
		}
		defer func() { <-botUploadSem }()
		most = botUploadMax
	}
	sem := uploadSem
	if r.ContentLength >= 0 && r.ContentLength <= smallUpload {
		sem = smallSem
	}
	if !turn(sem, uploadBusy, w, r) { // the free space is checked once it's this one's turn: the ones before it have written
		return
	}
	defer func() { <-sem }()
	// Not a retry of one made, which writes nothing. ponytail: one over 64 MB still meets RoomWriter's check while
	// its files are read; hash them without keeping them if a retry of a video on a full disk bites
	node, _ := a.device(r)
	if free, ok := store.FreeSpace(a.Store.Dir()); ok && free-max(r.ContentLength, 0) < store.DiskSpare && !a.Store.Known(node, r.Header.Get("Idempotency-Key")) {
		http.Error(w, errDiskFull.in(r), http.StatusInsufficientStorage)
		return
	}
	body := &idleBody{r: http.MaxBytesReader(w, r.Body, most), rc: http.NewResponseController(w)}
	r.Body = body
	mr, err := r.MultipartReader()
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	in := store.Meta{CreatedBy: a.whoami(r)} // multipart fields can't override these
	in.Creator, in.Bot = a.device(r)
	in.RequestID, in.IDLater = r.Header.Get("Idempotency-Key"), true
	owner, err := a.owner(r)
	if err != nil { // taken for someone else's: a retry would publish one deleted since again, resolves mark nothing
		whoIsDown(w, r)
		return
	}
	ui := r.Header.Get("Sec-Fetch-Site") == "same-origin" || r.Header.Get(appHeader) != ""
	asked := []string(nil)
	// The owner publishing from the page or the app has seen it; from a terminal (curl, an agent), not
	in.Seen, in.UI = owner && ui, ui
	// Of the fields in their order (one sent twice: the last counts), aside's left out, then of the files in any
	// order (the app's come from a dictionary)
	sum, files := sha256.New(), []string{}
	m, err := a.Store.Publish(&in, func(put func(string, io.Reader) error) error {
		for {
			p, err := mr.NextPart()
			if err == io.EOF {
				slices.Sort(files)
				io.WriteString(sum, strings.Join(files, ""))
				in.RequestSum = hex.EncodeToString(sum.Sum(nil))
				return nil
			} else if err != nil {
				return err
			}
			// Part.FileName() strips directories, so read the raw parameter.
			_, params, _ := mime.ParseMediaType(p.Header.Get("Content-Disposition"))
			if fn := params["filename"]; fn != "" {
				// A form's file name has its quotes and line breaks as %22, %0D, %0A (browsers', the app's), its fields don't:
				// by its own name, or a board is saved beside itself and a page misses its picture
				if ui && fn != in.Entry {
					fn = formUnescaper.Replace(fn)
				}
				file := sha256.New()
				if err := put(fn, io.TeeReader(p, file)); err != nil {
					return err
				}
				files = append(files, fmt.Sprintf("file %q %x\n", fn, file.Sum(nil)))
				continue
			}
			v, err := io.ReadAll(io.LimitReader(p, 64<<10+1))
			if err != nil { // what was read is cut short: never saved as if whole
				return fmt.Errorf("field %q: %w", p.FormName(), err)
			}
			if !slices.Contains(aside, p.FormName()) {
				fmt.Fprintf(sum, "%q %q\n", p.FormName(), v)
			}
			if len(v) > 64<<10 { // cut, it could end mid-character and drop the rest unseen
				return fmt.Errorf("field %q is too long (64 KB at most)", p.FormName())
			}
			switch s := strings.TrimSpace(string(v)); p.FormName() {
			case "id":
				in.ID = s
			case "title":
				in.Title = s
			case "description":
				in.Description = s
			case "change_note":
				in.ChangeNote = s
			case "entry":
				if in.Entry = s; ui { // the file's own name, spaces and all
					in.Entry = strings.ReplaceAll(string(v), "\r\n", "\n") // a form's field has every line break so
				}
			case "tags":
				in.Tags = splitTags(s)
			case "project":
				in.Project = s
			case "related":
				in.Related = splitTags(s)
				if in.Related == nil {
					in.Related = []string{} // sent empty: none
				}
			case "keep_files": // anything else as no would drop the files
				if in.KeepFiles, err = strconv.ParseBool(cmp.Or(s, "false")); err != nil {
					return fmt.Errorf("field keep_files: true or false")
				}
			case "base_version":
				if in.BaseVersion, err = strconv.Atoi(s); err != nil || in.BaseVersion < 1 {
					return fmt.Errorf("field base_version: a version number")
				}
			case "over": // the page's and the app's (store.Meta.Over)
				if in.Over, err = strconv.Atoi(s); err != nil || in.Over < 1 {
					return fmt.Errorf("field over: a version number")
				}
			case "resolves": // only the owner's agents say a comment is done (comments.go)
				if asked = splitTags(s); owner || in.Bot { // and a bot on its own artifact (mcp.go mayResolve)
					in.Resolves = asked
				}
			case "file": // without "@", curl sends the name, not the file
				return fmt.Errorf(`field file has no file: -F "file=@path"`)
			case "request_id":
				return fmt.Errorf("field request_id: send it as the header Idempotency-Key")
			default: // misspelled, it would be dropped unseen
				return fmt.Errorf("unknown field %q: id, title, description, tags, project, related, entry, change_note, keep_files, base_version and resolves are known, and files (file)", clip(p.FormName(), 50))
			}
		}
	})
	if err != nil && body.stalled {
		http.Error(w, words{"送信が止まりました", "The upload stopped sending"}.in(r), http.StatusRequestTimeout)
		return
	}
	if err != nil {
		a.httpErr(w, r, err)
		return
	}
	// The artifact as it is now; version: the one this request made (a retry's: the first one's, which a newer may
	// have followed), and what it answers is of that one
	out, v := a.describe(r, m), m.Made
	out["version"] = v
	if x, ok := m.At(v); ok {
		out["entry_url"] = a.VersionFileURL(m.ID, v, x.Entry)
	}
	if d := dropped(m, v); d != nil {
		out["dropped"] = d
	}
	if asked != nil { // someone else's ids all come back not resolved
		done, not := store.Resolved(m, asked, v)
		out["resolved"], out["not_resolved"], out["why"] = done, not, notResolvedWhy(m, not, owner || in.Bot)
	}
	writeJSON(w, out)
}

// turn waits up to uploadWait for a slot of sem, which the caller frees; false: the caller was told to come
// back later (503), or left.
func turn(sem chan struct{}, busy words, w http.ResponseWriter, r *http.Request) bool {
	select {
	case sem <- struct{}{}:
		return true
	case <-time.After(uploadWait):
		http.Error(w, busy.in(r), http.StatusServiceUnavailable)
	case <-r.Context().Done():
	}
	return false
}

var formUnescaper = strings.NewReplacer("%22", `"`, "%0D", "\r", "%0A", "\n")

func splitTags(s string) []string {
	var out []string
	for _, t := range strings.Split(s, ",") {
		if t = strings.TrimSpace(t); t != "" {
			out = append(out, t)
		}
	}
	return out
}

// listRow is an artifact as the app's list shows and searches it. Versions, files and comments are left out:
// the viewer reads them with GET /api/artifacts/{id} (a whole library's of them ran to megabytes on every open).
type listRow struct {
	ID           string    `json:"id"`
	Title        string    `json:"title"`
	Description  string    `json:"description,omitempty"`
	Tags         []string  `json:"tags,omitempty"`
	Project      string    `json:"project,omitempty"`
	Device       string    `json:"device,omitempty"` // the tailnet device that first published it (byDevice)
	Bot          bool      `json:"bot,omitempty"`    // that device is a bot: its name is whatever it calls itself
	Entry        string    `json:"entry"`
	Version      int       `json:"version"`
	Updated      time.Time `json:"updated"`
	Image        string    `json:"image,omitempty"` // the latest version's lead image (store.LeadImage), which the row leads with (Thumb)
	OpenComments int       `json:"open_comments,omitempty"`
	Related      []string  `json:"related,omitempty"`
	Done         bool      `json:"done,omitempty"`   // the owner finished with it (off their list until a new version)
	Kept         bool      `json:"kept,omitempty"`   // the owner keeps it to come back to (store.Meta.Kept)
	Unread       bool      `json:"unread,omitempty"` // the owner hasn't seen the latest version; to the owner only (ownersRows)
}

// listRowOf: s reads a board for the picture its row leads with (nil only where no row is a board: tests).
func listRowOf(s *store.Store, m *store.Meta) listRow {
	row := listRow{ID: m.ID, Title: m.Title, Description: m.Description, Tags: m.Tags, Project: m.Project, Device: m.Versions[0].CreatedBy, Bot: m.Versions[0].Bot, Entry: m.Entry,
		Version: m.Version, Updated: m.Updated, OpenComments: len(store.OpenComments(m)), Related: m.Related, Done: m.Done, Kept: m.Kept, Unread: m.Unread()}
	if i := s.LeadImage(m.ID, store.VersionInfo{Version: m.Version, Entry: m.Entry, Files: m.Files}); i >= 0 {
		row.Image = m.Files[i]
	}
	return row
}

// ownersRows: unread is the owner's (what they have looked at), not told to others.
func (a *App) ownersRows(r *http.Request, rows []listRow) []listRow {
	if !a.isOwner(r) {
		for i := range rows {
			rows[i].Unread = false
		}
	}
	return rows
}

// byDevice keeps the artifacts first published from device (its first version's created_by, any case); "": all.
func byDevice(list []*store.Meta, device string) []*store.Meta {
	if device == "" {
		return list
	}
	return slices.DeleteFunc(list, func(m *store.Meta) bool { return !strings.EqualFold(m.Versions[0].CreatedBy, device) })
}

// artifactRoutes are the JSON API for listing, publishing, editing and deleting artifacts.
func (a *App) artifactRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/artifacts", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Has("limit") { // a page (list.go)
			list, err := a.Store.List("", "", "")
			if err != nil {
				a.httpErr(w, r, err)
				return
			}
			p, err := a.listPageFor(r.Context(), a.visibleTo(r, list), parseListQuery(r))
			if err != nil {
				return // the page asked again, or left
			}
			if !a.isOwner(r) {
				p.Facets.KeptUnread = 0 // as ownersRows
			}
			writeBigJSON(w, r, map[string]any{"files_url": a.FilesURL, "version": Version, "colors": a.Settings.Load().Colors,
				"artifacts": a.ownersRows(r, p.Rows), "next": p.Next, "total": p.Total, "facets": p.Facets, "hits": p.Hits, "partial": p.Partial})
			return
		}
		list, err := a.Store.List(r.URL.Query().Get("q"), r.URL.Query().Get("tag"), r.URL.Query().Get("project"))
		if err != nil {
			a.httpErr(w, r, err)
			return
		}
		list = byDevice(a.visibleTo(r, list), r.URL.Query().Get("device")) // a bot sees only what it made
		rows := make([]listRow, len(list))
		for i, m := range list {
			rows[i] = listRowOf(a.Store, m)
		}
		writeBigJSON(w, r, map[string]any{"files_url": a.FilesURL, "artifacts": a.ownersRows(r, rows), "version": Version, "colors": a.Settings.Load().Colors})
	})
	// {kind, color}: the list's icon color for a kind ("" the default); the page reads them with the list
	mux.HandleFunc("POST /api/colors", uiOnly(a.ownerOnly(func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Kind, Color string }
		if !decodeBody(w, r, &in) {
			return
		}
		var bad error
		if err := a.Settings.Update(func(s *store.Settings) { bad = s.KindColor(in.Kind, in.Color) }); bad != nil {
			http.Error(w, bad.Error(), http.StatusBadRequest)
			return
		} else if err != nil {
			a.httpErr(w, r, err)
			return
		}
		writeJSON(w, map[string]any{"colors": a.Settings.Load().Colors})
	})))
	// ?v=: that version's files against the version before it (the page diffs the text itself)
	mux.HandleFunc("GET /api/artifacts/{id}/diff", func(w http.ResponseWriter, r *http.Request) {
		node, bot := a.device(r)
		m, err := a.mayTouch(r.PathValue("id"), node, bot)
		if err != nil {
			a.httpErr(w, r, err)
			return
		}
		v, _ := strconv.Atoi(r.URL.Query().Get("v"))
		from, files, err := a.Store.Diff(r.Context(), m.ID, v)
		if r.Context().Err() != nil {
			return // the page left
		}
		if err != nil {
			a.httpErr(w, r, err)
			return
		}
		writeJSON(w, map[string]any{"from": from, "to": v, "files": files})
	})
	// ?q=: the artifacts whose latest version's text holds it (the list's own fields are searched in the page)
	mux.HandleFunc("GET /api/search", func(w http.ResponseWriter, r *http.Request) {
		list, err := a.Store.List("", "", "")
		if err != nil {
			a.httpErr(w, r, err)
			return
		}
		hits, partial, err := a.textHits(r.Context(), a.visibleTo(r, list), r.URL.Query().Get("q"))
		if err != nil {
			return // the page asked again, or left
		}
		writeJSON(w, map[string]any{"hits": hits, "partial": partial})
	})
	mux.HandleFunc("GET /api/artifacts/{id}", func(w http.ResponseWriter, r *http.Request) {
		node, bot := a.device(r)
		m, err := a.mayTouch(r.PathValue("id"), node, bot)
		if err != nil {
			a.httpErr(w, r, err)
			return
		}
		writeBigJSON(w, r, a.describe(r, m))
	})
	mux.HandleFunc("GET /api/artifacts/{id}/thumb", func(w http.ResponseWriter, r *http.Request) {
		// v is required: an unversioned URL would be cached as immutable and go stale on the next publish.
		// The page adds k=3 (store's thumbFile), which isn't read here: only the browser's cache tells them apart.
		v, _ := strconv.Atoi(r.URL.Query().Get("v"))
		p, err := a.Store.Thumb(r.Context(), r.PathValue("id"), v)
		if err != nil {
			w.Header().Set("Cache-Control", "no-store") // e.g. ffmpeg installed later
			a.httpErr(w, r, err)
			return
		}
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		w.Header().Set("Content-Type", "image/jpeg")
		http.ServeFile(w, r, p)
	})
	// A PDF's first page or a video's first frame, for its node on a board (f: the file, by its path in version v)
	mux.HandleFunc("GET /api/artifacts/{id}/cover", func(w http.ResponseWriter, r *http.Request) {
		v, _ := strconv.Atoi(r.URL.Query().Get("v"))
		p, err := a.Store.Cover(r.Context(), r.PathValue("id"), v, r.URL.Query().Get("f"))
		if err != nil {
			w.Header().Set("Cache-Control", "no-store")
			a.httpErr(w, r, err)
			return
		}
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		w.Header().Set("Content-Type", "image/jpeg")
		http.ServeFile(w, r, p)
	})
	mux.HandleFunc("POST /api/artifacts", a.upload)
	// JSON {title?, description?, tags?, tags_was?}: an absent field is kept. tags_was: the tags as they were shown (Edit). A cross-site page can't send this
	// (PATCH with JSON needs CORS), and csrfGuard refuses other origins anyway.
	mux.HandleFunc("PATCH /api/artifacts/{id}", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			EditIn
			TagsWas []string `json:"tags_was"`
		}
		if !decodeBody(w, r, &in) {
			return
		}
		if in.ID != "" && in.ID != r.PathValue("id") { // MCP's field: here the path says it
			http.Error(w, "id: another artifact than the path's", http.StatusBadRequest)
			return
		}
		node, bot := a.device(r)
		m, err := a.Store.Edit(r.PathValue("id"), store.Device{Node: node, Bot: bot}, in.Title, in.Description, in.Tags, in.Project, in.Related, in.TagsWas...)
		if err != nil {
			a.httpErr(w, r, err)
			return
		}
		writeJSON(w, a.describe(r, m))
	})
	mux.HandleFunc("DELETE /api/artifacts/{id}/versions/{v}", func(w http.ResponseWriter, r *http.Request) {
		v, err := strconv.Atoi(r.PathValue("v"))
		if err != nil || v < 1 {
			a.httpErr(w, r, store.ErrNotFound)
			return
		}
		m, err := a.Store.DeleteVersion(r.PathValue("id"), v)
		if err != nil {
			a.httpErr(w, r, err)
			return
		}
		audit(a.whoami(r), "deleted %s v%d", m.ID, v)
		writeJSON(w, a.describe(r, m))
	})
	// ?latest=<n>: the newest version the person saw. One published meanwhile would go unseen: 409.
	mux.HandleFunc("DELETE /api/artifacts/{id}", func(w http.ResponseWriter, r *http.Request) {
		latest, err := strconv.Atoi(r.URL.Query().Get("latest"))
		if err != nil || latest < 1 {
			http.Error(w, "latest (the newest version you saw) is required", http.StatusBadRequest)
			return
		}
		if err := a.Store.Delete(r.PathValue("id"), latest); err != nil {
			a.httpErr(w, r, err)
			return
		}
		audit(a.whoami(r), "deleted %s", r.PathValue("id"))
		w.WriteHeader(http.StatusNoContent)
	})
}
