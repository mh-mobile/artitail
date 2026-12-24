package server

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"log"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"time"

	"artitail/internal/store"
)

var exportSem, importSem = make(chan struct{}, 1), make(chan struct{}, 1)

// A backup POST /api/export made, waiting to be saved from GET /api/export?t=<token>: one at a time (a new one
// replaces it), for exportKeep, as often as it's asked for meanwhile (a download may be asked for again).
var (
	exportKeep  = 5 * time.Minute
	exportMu    sync.Mutex
	exportReady struct{ token, file string }
)

// buildExport makes a backup in a temp file; the caller removes it. One at a time: a client that gives up while
// waiting doesn't start one, and one nobody waits for any more stops. Not when the disk can't hold it.
func (a *App) buildExport(ctx context.Context) (*os.File, int, error) {
	select {
	case exportSem <- struct{}{}:
		defer func() { <-exportSem }()
	case <-ctx.Done():
		return nil, 0, ctx.Err()
	}
	// Left free as after an MCP publish, not an upload: the zip goes within minutes, and macOS undercounts (mcpSpare)
	if free, ok := store.FreeSpace(a.Store.Dir()); ok && free-a.Store.Size() < mcpSpare {
		return nil, 0, errDiskFull
	}
	f, err := os.CreateTemp(filepath.Join(a.Store.Dir(), ".tmp"), "export-*.zip")
	if err != nil {
		return nil, 0, err
	}
	// watched as it grows: kept files go in once per version, and the Mac's other writes go on meanwhile
	n, err := a.Store.Export(store.CtxWriter{Ctx: ctx, W: &store.RoomWriter{Dir: a.Store.Dir(), Spare: mcpSpare, W: f}})
	if err != nil {
		f.Close()
		os.Remove(f.Name())
		if errors.Is(err, store.ErrDiskFull) {
			err = errDiskFull // said as the check above says it
		}
		return nil, 0, err
	}
	return f, n, nil
}

// exportFailed answers why a backup wasn't made: what couldn't be read, or the disk; nothing to a client gone.
func exportFailed(w http.ResponseWriter, r *http.Request, err error) {
	if left := store.ErrLeftOut(nil); errors.As(err, &left) {
		http.Error(w, pageText(r, left), http.StatusInternalServerError)
	} else if errors.Is(err, errDiskFull) {
		http.Error(w, words{errDiskFull.Ja + "（書き出すには、成果物と同じくらいの空きが要ります）", errDiskFull.En + " (exporting needs about as much free space as the artifacts take)"}.in(r), http.StatusInsufficientStorage)
	} else if r.Context().Err() == nil {
		serverErr(w, r, "export", err)
	}
}

func sendExport(w http.ResponseWriter, r *http.Request, f *os.File) {
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", `attachment; filename="artitail-backup-`+time.Now().Format("20060102")+`.zip"`)
	w.Header().Set("Cache-Control", "no-store")
	http.ServeContent(idleWriter{w, http.NewResponseController(w)}, r, "", time.Time{}, f) // sets the length
}

// importMaxBytes: a backup sent over HTTP (bigger ones: artitail -import).
const importMaxBytes = 8 << 30

// backupRoutes make and restore backups, and zip one version.
func (a *App) backupRoutes(mux *http.ServeMux) {
	// Backup: every artifact as one zip. Made in a temp file first, so a failure is an error, not a download that
	// looks complete; and a slow phone holds up nothing but its own download. Another site can't make the server
	// build it again and again: csrfGuard.
	// The page asks with POST, which answers where to save the zip from once it's made (or why it wasn't), so the
	// page holds none of it (an iPhone can't keep a backup of videos in memory) and it's made once.
	mux.HandleFunc("POST /api/export", func(w http.ResponseWriter, r *http.Request) {
		f, n, err := a.buildExport(r.Context())
		if err != nil {
			exportFailed(w, r, err)
			return
		}
		f.Close()
		b := make([]byte, 16)
		rand.Read(b)
		token, file := base64.RawURLEncoding.EncodeToString(b), f.Name()
		exportMu.Lock()
		if exportReady.file != "" {
			os.Remove(exportReady.file) // a save of it under way goes on: it has it open
		}
		exportReady.token, exportReady.file = token, file
		exportMu.Unlock()
		time.AfterFunc(exportKeep, func() {
			exportMu.Lock()
			defer exportMu.Unlock()
			if exportReady.file == file {
				exportReady.token, exportReady.file = "", ""
			}
			os.Remove(file)
		})
		audit(a.whoami(r), "exported a backup of %d artifacts", n)
		writeJSON(w, map[string]string{"url": "/api/export?t=" + token})
	})
	// ?t=: the one POST made. Without: made now and sent (curl).
	mux.HandleFunc("GET /api/export", func(w http.ResponseWriter, r *http.Request) {
		if t := r.URL.Query().Get("t"); t != "" {
			var f *os.File
			exportMu.Lock()
			if t == exportReady.token {
				f, _ = os.Open(exportReady.file)
			}
			exportMu.Unlock()
			if f == nil {
				http.Error(w, words{"この書き出しは期限が切れました。もう一度書き出してください", "This export has expired. Export again"}.in(r), http.StatusNotFound)
				return
			}
			defer f.Close()
			sendExport(w, r, f)
			return
		}
		f, n, err := a.buildExport(r.Context())
		if err != nil {
			exportFailed(w, r, err)
			return
		}
		defer os.Remove(f.Name())
		defer f.Close()
		audit(a.whoami(r), "exported a backup of %d artifacts", n)
		sendExport(w, r, f)
	})
	// One version as a zip of plain files in a folder named after the title: for sending to someone, so
	// it opens as it is (not the backup layout, and no device names). Streamed: a failure midway breaks the
	// connection instead of ending a zip that looks complete.
	mux.HandleFunc("GET /api/artifacts/{id}/versions/{v}/zip", func(w http.ResponseWriter, r *http.Request) {
		v, _ := strconv.Atoi(r.PathValue("v"))
		m, err := a.Store.Get(r.PathValue("id"))
		if err != nil {
			a.httpErr(w, r, err)
			return
		}
		ver, ok := m.At(v)
		if !ok || v < 1 {
			a.httpErr(w, r, store.ErrNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/zip")
		w.Header().Set("Content-Disposition", "attachment") // the page names the file
		w.Header().Set("Cache-Control", "no-store")
		if err := a.Store.ZipVersion(store.CtxWriter{Ctx: r.Context(), W: idleWriter{w, http.NewResponseController(w)}}, m, ver); err != nil {
			log.Printf("zip %s v%d: %q", m.ID, v, err)
			panic(http.ErrAbortHandler) // cut the connection: the client must not get a "complete" broken zip
		}
	})
	// The zip as the body (Content-Type application/zip: a form can't send that cross-site, on top of csrfGuard).
	// Adds the artifacts that aren't here; one that is stays as it is. One bad artifact is reported and the rest go in.
	// The owner's only: another member's import would keep the artifacts it added from the owner's own import of
	// the same backup (what is here is skipped), comments and all.
	mux.HandleFunc("POST /api/import", a.ownerOnly(func(w http.ResponseWriter, r *http.Request) {
		if ct, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); ct != "application/zip" {
			http.Error(w, "send the zip with Content-Type: application/zip", http.StatusUnsupportedMediaType)
			return
		}
		select { // one at a time: each can take gigabytes of disk while it's checked
		case importSem <- struct{}{}:
			defer func() { <-importSem }()
		case <-time.After(uploadWait): // as an upload: not a silent wait behind one that takes minutes
			http.Error(w, words{"ほかのバックアップを読み込んでいます。終わってから、もう一度送ってください", "Another backup is being imported. Send this one again once it's done"}.in(r), http.StatusServiceUnavailable)
			return
		case <-r.Context().Done():
			return
		}
		if free, ok := store.FreeSpace(a.Store.Dir()); ok && free-max(r.ContentLength, 0) < store.DiskSpare {
			http.Error(w, errDiskFull.in(r), http.StatusInsufficientStorage)
			return
		}
		f, err := os.CreateTemp(filepath.Join(a.Store.Dir(), ".tmp"), "import-*.zip")
		if err != nil {
			serverErr(w, r, "import", err)
			return
		}
		defer os.Remove(f.Name())
		defer f.Close()
		// The room is watched while it comes: a body of no stated length passed the check above as 0 bytes
		n, err := io.Copy(&store.RoomWriter{Dir: a.Store.Dir(), W: f}, &idleBody{r: http.MaxBytesReader(w, r.Body, importMaxBytes), rc: http.NewResponseController(w)})
		if errors.Is(err, store.ErrDiskFull) {
			http.Error(w, errDiskFull.in(r), http.StatusInsufficientStorage)
			return
		} else if mb := (*http.MaxBytesError)(nil); errors.As(err, &mb) {
			http.Error(w, fmt.Sprintf("larger than %d GB: on the server, stop the service and run artitail -import", importMaxBytes>>30), http.StatusRequestEntityTooLarge)
			return
		} else if err != nil {
			http.Error(w, "upload cut short", http.StatusBadRequest)
			return
		}
		res, err := a.Store.ImportContext(r.Context(), f, n, true)
		if err != nil && r.Context().Err() != nil { // the client went away: stopped, and what went in stays
			if res != nil {
				audit(a.whoami(r), "imported part of a backup (the client went away): %d added", len(res.Added))
			}
			return
		}
		if errors.Is(err, store.ErrBadBackup) {
			a.httpErr(w, r, err) // 400, in Japanese
			return
		} else if err != nil {
			serverErr(w, r, "import", err)
			return
		}
		audit(a.whoami(r), "imported a backup: %d added, %d already here, %d failed", len(res.Added), len(res.Skipped), len(res.Failed))
		writeJSON(w, res)
	}))
}
