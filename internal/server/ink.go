package server

import (
	"bytes"
	"image/png"
	"io"
	"net/http"
	"os"
	"time"

	"artitail/internal/store"
)

// serveInk shows ink (.ink) as the SVG drawn from its strokes (store.InkSVG): an image, so <img> takes it (a
// board's handwriting on the page without scripts, a share). Nothing of the file goes in but numbers and the
// colors it was checked for. One that can't be read (kept from before, or imported) shows its source.
func serveInk(w http.ResponseWriter, r *http.Request, f *os.File, title string) {
	slot := boardSlots(r)
	select {
	case slot <- struct{}{}:
		defer func() { <-slot }()
	case <-time.After(mdWait):
		serveSource(w, io.LimitReader(f, store.InkMax+1), title)
		return
	case <-r.Context().Done():
		return
	}
	b, err := io.ReadAll(io.LimitReader(f, store.InkMax+1))
	if err != nil {
		serverErr(w, r, "files", err)
		return
	}
	d, err := store.ParseInk(b)
	if err != nil {
		serveSource(w, bytes.NewReader(b), title)
		return
	}
	w.Header().Set("Content-Type", "image/svg+xml")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "sandbox; default-src 'none'; style-src 'unsafe-inline'")
	w.Write(store.InkSVG(d))
}

// inkPNG draws ink as a PNG, its long side side pixels at most: for those that read pictures, not SVG (an agent,
// the owner's questions). nil if it can't be read.
func inkPNG(f io.Reader, side int) []byte {
	b, err := io.ReadAll(io.LimitReader(f, store.InkMax+1))
	if err != nil {
		return nil
	}
	d, err := store.ParseInk(b)
	if err != nil {
		return nil
	}
	var out bytes.Buffer
	if png.Encode(&out, store.InkImage(d, side, false)) != nil {
		return nil
	}
	return out.Bytes()
}
