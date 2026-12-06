package main

import (
	"fmt"
	"io"
	"mime"
	"net/http"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"
)

var uploadMax int64 = 8 << 30 // one upload (a long video fits)

// ponytail: a few uploads at once, each checked against the free space as it starts; one of unknown length can
// still write up to uploadMax past diskSpare (each of them). Check the free space while writing if that bites.
var uploadSem = make(chan struct{}, 2)

// How long an upload waits for its turn before it's told to try again (a person or an agent's curl would
// otherwise wait, silently, behind uploads that take minutes or stopped sending)
var uploadWait = 10 * time.Second

var errDiskFull = words{"この Mac のディスクの空きが足りません", "This Mac is short of free disk space"}

// upload accepts multipart: fields id, title, description, tags (comma separated), project (new artifacts only), entry;
// any file part is stored under its filename, which may include directories
// (curl -F "file=@logo.png;filename=assets/logo.png").
// Uploads come from anyone on the tailnet: bounded in size, in number at once, in time without sending, and by the
// disk's free space.
func (a *App) upload(w http.ResponseWriter, r *http.Request) {
	select { // the free space is checked once it's this one's turn: the ones before it have written
	case uploadSem <- struct{}{}:
		defer func() { <-uploadSem }()
	case <-time.After(uploadWait):
		http.Error(w, words{"ほかの送信が終わっていません。少し待ってから、もう一度送ってください", "Another upload hasn't finished. Wait a little, then send it again"}.in(r), http.StatusServiceUnavailable)
		return
	case <-r.Context().Done():
		return
	}
	if free, ok := freeSpace(a.store.dir); ok && free-max(r.ContentLength, 0) < diskSpare {
		http.Error(w, errDiskFull.in(r), http.StatusInsufficientStorage)
		return
	}
	body := &idleBody{r: http.MaxBytesReader(w, r.Body, uploadMax), rc: http.NewResponseController(w)}
	r.Body = body
	mr, err := r.MultipartReader()
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	in := Meta{CreatedBy: a.whoami(r)} // multipart fields can't override these
	in.Creator, in.Bot = a.device(r)
	owner, asked := a.isOwner(r), []string(nil)
	m, err := a.store.Publish(&in, func(put func(string, io.Reader) error) error {
		for {
			p, err := mr.NextPart()
			if err == io.EOF {
				return nil
			} else if err != nil {
				return err
			}
			// Part.FileName() strips directories, so read the raw parameter.
			_, params, _ := mime.ParseMediaType(p.Header.Get("Content-Disposition"))
			if fn := params["filename"]; fn != "" {
				if err := put(fn, p); err != nil {
					return err
				}
				continue
			}
			v, err := io.ReadAll(io.LimitReader(p, 64<<10+1))
			if err != nil { // what was read is cut short: never saved as if whole
				return fmt.Errorf("field %q: %w", p.FormName(), err)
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
			case "entry":
				in.Entry = s
			case "tags":
				in.Tags = splitTags(s)
			case "project":
				in.Project = s
			case "resolves": // only the owner's agents say a comment is done (comments.go)
				if asked = splitTags(s); owner {
					in.Resolves = asked
				}
			}
		}
	})
	if err != nil && body.stalled {
		http.Error(w, words{"送信が止まりました", "The upload stopped sending"}.in(r), http.StatusRequestTimeout)
		return
	}
	if err != nil {
		httpErr(w, r, err)
		return
	}
	out := a.describe(m)
	if asked != nil { // someone else's ids all come back not resolved
		out["resolved"], out["not_resolved"] = resolved(m, asked)
	}
	writeJSON(w, out)
}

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
	Entry        string    `json:"entry"`
	Version      int       `json:"version"`
	Updated      time.Time `json:"updated"`
	Image        string    `json:"image,omitempty"` // the latest version's first image, which the row leads with (Thumb)
	OpenComments int       `json:"open_comments,omitempty"`
}

func listRowOf(m *Meta) listRow {
	row := listRow{ID: m.ID, Title: m.Title, Description: m.Description, Tags: m.Tags, Project: m.Project, Device: m.Versions[0].CreatedBy, Entry: m.Entry,
		Version: m.Version, Updated: m.Updated, OpenComments: len(openComments(m))}
	if i := slices.IndexFunc(m.Files, func(f string) bool { _, ok := thumbImage[strings.ToLower(path.Ext(f))]; return ok }); i >= 0 {
		row.Image = m.Files[i]
	}
	return row
}

// byDevice keeps the artifacts first published from device (its first version's created_by, any case); "": all.
func byDevice(list []*Meta, device string) []*Meta {
	if device == "" {
		return list
	}
	return slices.DeleteFunc(list, func(m *Meta) bool { return !strings.EqualFold(m.Versions[0].CreatedBy, device) })
}

// artifactRoutes are the JSON API for listing, publishing, editing and deleting artifacts.
func (a *App) artifactRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/artifacts", func(w http.ResponseWriter, r *http.Request) {
		list, err := a.store.List(r.URL.Query().Get("q"), r.URL.Query().Get("tag"), r.URL.Query().Get("project"))
		if err != nil {
			httpErr(w, r, err)
			return
		}
		list = byDevice(a.visibleTo(r, list), r.URL.Query().Get("device")) // a bot sees only what it made
		rows := make([]listRow, len(list))
		for i, m := range list {
			rows[i] = listRowOf(m)
		}
		writeJSON(w, map[string]any{"files_url": a.filesURL, "artifacts": rows, "version": version})
	})
	mux.HandleFunc("GET /api/artifacts/{id}", func(w http.ResponseWriter, r *http.Request) {
		node, bot := a.device(r)
		m, err := a.mayTouch(r.PathValue("id"), node, bot)
		if err != nil {
			httpErr(w, r, err)
			return
		}
		writeJSON(w, a.describe(m))
	})
	mux.HandleFunc("GET /api/artifacts/{id}/thumb", func(w http.ResponseWriter, r *http.Request) {
		// v is required: an unversioned URL would be cached as immutable and go stale on the next publish.
		// The page adds k=2 (thumb.go thumbFile), which isn't read here: only the browser's cache tells them apart.
		v, _ := strconv.Atoi(r.URL.Query().Get("v"))
		p, err := a.store.Thumb(r.Context(), r.PathValue("id"), v)
		if err != nil {
			w.Header().Set("Cache-Control", "no-store") // e.g. ffmpeg installed later
			httpErr(w, r, err)
			return
		}
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		w.Header().Set("Content-Type", "image/jpeg")
		http.ServeFile(w, r, p)
	})
	mux.HandleFunc("POST /api/artifacts", a.upload)
	// JSON {title?, description?, tags?}: an absent field is kept. A cross-site page can't send this
	// (PATCH with JSON needs CORS), and csrfGuard refuses other origins anyway.
	mux.HandleFunc("PATCH /api/artifacts/{id}", func(w http.ResponseWriter, r *http.Request) {
		var in EditIn
		if !decodeBody(w, r, &in) {
			return
		}
		node, bot := a.device(r)
		if _, err := a.mayTouch(r.PathValue("id"), node, bot); err != nil { // its creator never changes
			httpErr(w, r, err)
			return
		}
		m, err := a.store.Edit(r.PathValue("id"), in.Title, in.Description, in.Tags, in.Project)
		if err != nil {
			httpErr(w, r, err)
			return
		}
		writeJSON(w, a.describe(m))
	})
	mux.HandleFunc("DELETE /api/artifacts/{id}/versions/{v}", func(w http.ResponseWriter, r *http.Request) {
		v, err := strconv.Atoi(r.PathValue("v"))
		if err != nil || v < 1 {
			httpErr(w, r, errNotFound)
			return
		}
		m, err := a.store.DeleteVersion(r.PathValue("id"), v)
		if err != nil {
			httpErr(w, r, err)
			return
		}
		audit(a.whoami(r), "deleted %s v%d", m.ID, v)
		writeJSON(w, a.describe(m))
	})
	// ?latest=<n>: the newest version the person saw. One published meanwhile would go unseen: 409.
	mux.HandleFunc("DELETE /api/artifacts/{id}", func(w http.ResponseWriter, r *http.Request) {
		latest, err := strconv.Atoi(r.URL.Query().Get("latest"))
		if err != nil || latest < 1 {
			http.Error(w, "latest (the newest version you saw) is required", http.StatusBadRequest)
			return
		}
		if err := a.store.Delete(r.PathValue("id"), latest); err != nil {
			httpErr(w, r, err)
			return
		}
		audit(a.whoami(r), "deleted %s", r.PathValue("id"))
		w.WriteHeader(http.StatusNoContent)
	})
}
