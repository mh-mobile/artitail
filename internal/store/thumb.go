package store

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	_ "image/gif"
	"image/jpeg"
	_ "image/png"
	"io"
	"log"
	"math"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// GETs can trigger ffmpeg or decoding a photo (even from artifact pages), and so can questions: one at a time
var thumbSem = make(chan struct{}, 1)

// A thumbnail that couldn't be made is tried again after this (ffmpeg installed or upgraded, or it ran out of time on a busy Mac).
const thumbRetry = 24 * time.Hour

// VideoDemux is ffmpeg's demuxer for a video file by its extension; "" if it isn't one.
func VideoDemux(name string) string {
	return map[string]string{".mp4": "mov", ".mov": "mov", ".m4v": "mov", ".webm": "matroska"}[strings.ToLower(path.Ext(name))]
}

// IsAudio: a sound the viewer plays (the page's kind(), the app's Kind).
func IsAudio(name string) bool {
	return slices.Contains([]string{".mp3", ".m4a", ".wav", ".aac"}, strings.ToLower(path.Ext(name)))
}

// The decoders ffmpeg may run: what phones, browsers and common tools record. Anyone on the tailnet can upload,
// and every other decoder ffmpeg has is attack surface (a video in another codec gets no thumbnail).
// Decoder names, not codecs: AV1 is decoded by libdav1d, VP8/VP9 maybe by libvpx.
const videoDecoders = "h264,hevc,vp8,libvpx,vp9,libvpx-vp9,av1,libdav1d,mpeg4,prores,mjpeg"

// The largest frame decoded, in pixels (8K video is 7680×4320); ffmpeg's own limit is none.
var videoMaxPixels = 8192 * 8192

// videoFrame returns one JPEG frame of the video at ss seconds, filtered by vf. The demuxer is pinned to the
// container the extension claims and only local files may be opened, so a playlist disguised as .mp4 can't make
// ffmpeg read other files or URLs. exec.ErrNotFound: no ffmpeg. An error also when there's no frame there
// (past the end, say: ffmpeg may then exit 0 with nothing).
func videoFrame(ctx context.Context, in, demux string, ss float64, vf string) ([]byte, error) {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		return nil, err
	}
	run, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	var stderr bytes.Buffer
	cmd := exec.CommandContext(run, ffmpeg, "-nostdin", "-loglevel", "error", "-protocol_whitelist", "file",
		"-codec_whitelist", videoDecoders, "-max_pixels", strconv.Itoa(videoMaxPixels), "-ss", strconv.FormatFloat(ss, 'f', 3, 64), "-f", demux, "-i", in, "-frames:v", "1",
		"-vf", vf, "-q:v", "4", "-f", "mjpeg", "-")
	cmd.Stderr = &stderr
	b, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("%v: %s", err, stderr.Bytes())
	}
	if !bytes.HasPrefix(b, []byte{0xFF, 0xD8}) {
		return nil, errors.New("no frame there")
	}
	return b, nil
}

// Frame returns the frame of version v's video entry at sec seconds, at most 1280px on a side; nil if there
// is none (no ffmpeg, a video it can't read, a time past the end).
func (s *Store) Frame(ctx context.Context, id string, ver VersionInfo, sec float64) ([]byte, error) {
	demux := VideoDemux(ver.Entry)
	if demux == "" {
		return nil, nil
	}
	select {
	case thumbSem <- struct{}{}:
		defer func() { <-thumbSem }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	in := filepath.Join(s.dir, id, fmt.Sprintf("v%d", ver.Version), filepath.FromSlash(ver.Entry))
	b, err := videoFrame(ctx, in, demux, sec, "scale='min(1280,iw)':'min(1280,ih)':force_original_aspect_ratio=decrease")
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err != nil {
		log.Printf("frame %s v%d at %.3f: %q", id, ver.Version, sec, err) // quoted: it can carry file names
		return nil, nil
	}
	return b, nil
}

// Thumb returns the path of a 176px square JPEG of what the list shows for version v (lead in
// internal/server/ui/js): its lead image (LeadImage: the entry, else the first by order; a board's, the first it
// shows), else its video entry, else its HTML entry as drawn (pageThumb). Made on first use (ffmpeg for a video); versions never change after
// publish, so the file is valid forever. ErrNotFound if v is missing, it has none, the image is of a kind Go
// can't read (WebP, HEIC, SVG…: the list shows the file itself), or ffmpeg or qlmanage is unavailable.
func (s *Store) Thumb(ctx context.Context, id string, v int) (string, error) {
	m, err := s.get(id)
	if err != nil {
		return "", err
	}
	ver, ok := m.At(v)
	if v < 1 || !ok {
		return "", ErrNotFound
	}
	dir := filepath.Join(s.dir, id, fmt.Sprintf("v%d", v))
	if IsInk(ver.Entry) { // a whiteboard: drawn here, whole (not cut to the square)
		return s.cached(ctx, id, v, fmt.Sprintf(thumbFile, v), fmt.Sprintf(thumbFailed, v), func(context.Context) ([]byte, error) {
			d, err := readInk(filepath.Join(dir, filepath.FromSlash(ver.Entry)))
			if err != nil {
				return nil, err
			}
			var buf bytes.Buffer
			err = jpeg.Encode(&buf, InkImage(d, 176, true), &jpeg.Options{Quality: 85})
			return buf.Bytes(), err
		}, "")
	}
	ext := func(f string) string { return strings.ToLower(path.Ext(f)) }
	pic := s.LeadImage(id, ver)
	demux := VideoDemux(ver.Entry)
	page := pic < 0 && demux == "" && (ext(ver.Entry) == ".html" || ext(ver.Entry) == ".htm")
	if pic >= 0 && !thumbImage[ext(ver.Files[pic])] || pic < 0 && demux == "" && !page {
		return "", ErrNotFound
	}
	file, failed := thumbFile, thumbFailed
	if IsBoard(ver.Entry) {
		file, failed = boardThumbFile, boardThumbFailed
	}
	return s.cached(ctx, id, v, fmt.Sprintf(file, v), fmt.Sprintf(failed, v), func(ctx context.Context) ([]byte, error) {
		if pic >= 0 {
			return imageThumb(filepath.Join(dir, filepath.FromSlash(ver.Files[pic])))
		} else if page {
			return pageThumb(ctx, filepath.Join(dir, filepath.FromSlash(ver.Entry)))
		}
		return videoFrame(ctx, filepath.Join(dir, filepath.FromSlash(ver.Entry)), demux, 0.1, "scale=176:176:force_original_aspect_ratio=increase,crop=176:176")
	}, "")
}

// Cover returns the path of a picture of version v's file f, for its node on a board: a PDF's first page as Quick
// Look draws it (qlmanage, macOS's), or a video's first frame (ffmpeg), 640px at most on a side, not cut. Made on
// first use and kept with the version (covers-v<N>/). ErrNotFound if f isn't a file of v, isn't a PDF or a video,
// or can't be drawn (no qlmanage, as on Linux, or no ffmpeg).
func (s *Store) Cover(ctx context.Context, id string, v int, f string) (string, error) {
	m, err := s.get(id)
	if err != nil {
		return "", err
	}
	ver, ok := m.At(v)
	if v < 1 || !ok || !slices.Contains(ver.Files, f) {
		return "", ErrNotFound
	}
	in := filepath.Join(s.dir, id, fmt.Sprintf("v%d", v), filepath.FromSlash(f))
	var pic func(context.Context) ([]byte, error)
	switch demux := VideoDemux(f); {
	case strings.EqualFold(path.Ext(f), ".pdf"):
		pic = func(ctx context.Context) ([]byte, error) { return pdfCover(ctx, in) }
	case demux != "":
		pic = func(ctx context.Context) ([]byte, error) {
			return videoFrame(ctx, in, demux, 0.1, "scale='min(640,iw)':'min(640,ih)':force_original_aspect_ratio=decrease")
		}
	default:
		return "", ErrNotFound
	}
	h := sha256.Sum256([]byte(f))
	key := hex.EncodeToString(h[:8])
	name := filepath.Join(fmt.Sprintf(coverDir, v), key)
	s.carryCover(m, v, f, in, name, key)
	return s.cached(ctx, id, v, name+".jpg", name+".failed", pic, f)
}

// carryCover links the cover of the same file in another version (a board's save carries its files over as hard
// links) as version v's, so it isn't drawn again on every save; or its .failed (its time kept), so one that hangs
// Quick Look isn't tried again on every save either.
func (s *Store) carryCover(m *Meta, v int, f, in, name, key string) {
	out := filepath.Join(s.dir, m.ID, name)
	fi, err := os.Stat(in)
	_, oerr := os.Stat(out + ".jpg")
	_, ferr := os.Stat(out + ".failed")
	if oerr == nil || ferr == nil || err != nil {
		return
	}
	for _, w := range m.Versions {
		if w.Version == v || !slices.Contains(w.Files, f) {
			continue
		}
		wi, err := os.Stat(filepath.Join(s.dir, m.ID, fmt.Sprintf("v%d", w.Version), filepath.FromSlash(f)))
		if err != nil || !os.SameFile(fi, wi) {
			continue
		}
		old := filepath.Join(s.dir, m.ID, fmt.Sprintf(coverDir, w.Version), key)
		for _, ext := range []string{".jpg", ".failed"} {
			if fi, cerr := os.Stat(old + ext); cerr == nil && (ext != ".jpg" || fi.Size() > 0) {
				s.InArtifact(m.ID, v, func() { os.MkdirAll(filepath.Dir(out), 0o700); os.Link(old+ext, out+ext) })
				return
			}
		}
	}
}

// made: the picture p is there; one a power cut left empty isn't, and is made again
func made(p string) bool { fi, err := os.Stat(p); return err == nil && fi.Size() > 0 }

// A version's covers (Cover), each named by its file's path
const coverDir = "covers-v%d"

// cached returns the path of the picture out (in id's folder), made by pic on first use, one at a time; one that
// failed (failed is written) isn't tried again for thumbRetry.
func (s *Store) cached(ctx context.Context, id string, v int, out, failed string, pic func(context.Context) ([]byte, error), what string) (string, error) {
	out, failed = filepath.Join(s.dir, id, out), filepath.Join(s.dir, id, failed)
	if made(out) {
		return out, nil
	}
	failedLately := func() bool { fi, err := os.Stat(failed); return err == nil && time.Since(fi.ModTime()) < thumbRetry }
	if failedLately() { // not ffmpeg on every GET for a video it can't do
		return "", ErrNotFound
	}
	select {
	case thumbSem <- struct{}{}:
		defer func() { <-thumbSem }()
	case <-ctx.Done(): // client gave up; don't queue behind other jobs
		return "", ctx.Err()
	}
	// Made, or failed, while we waited (the list asks for a thumbnail from several requests at once)
	if made(out) {
		return out, nil
	}
	if failedLately() {
		return "", ErrNotFound
	}
	// Made to the end (20 s at most) also when the client goes: else one that keeps giving up (a phone scrolling
	// past) has it begun again each time, and nothing kept says it failed, while the others wait
	b, err := pic(context.WithoutCancel(ctx))
	if errors.Is(err, exec.ErrNotFound) {
		return "", ErrNotFound
	}
	if err != nil {
		// quoted: it can carry file names. Kept: the file's own (bad, no frame or 20 s)
		if what != "" {
			what = fmt.Sprintf(" %q", what) // a cover's file
		}
		log.Printf("thumb %s v%d%s: %q", id, v, what, err)
		s.InArtifact(id, v, func() { os.MkdirAll(filepath.Dir(failed), 0o700); os.WriteFile(failed, nil, 0o600) })
		return "", ErrNotFound
	}
	// Written in .tmp, not the artifact dir, so a concurrent Delete can't trip over it.
	tmp, err := os.CreateTemp(filepath.Join(s.dir, ".tmp"), "thumb-*.jpg")
	if err != nil {
		return "", err
	}
	defer os.Remove(tmp.Name())
	_, werr := tmp.Write(b)
	if err := errors.Join(werr, tmp.Sync(), tmp.Close()); err != nil { // on the disk before it has its name: it is trusted for good
		return "", err
	}
	var rerr error = ErrNotFound
	s.InArtifact(id, v, func() { os.MkdirAll(filepath.Dir(out), 0o700); rerr = os.Rename(tmp.Name(), out) })
	return out, rerr
}

// A version's thumbnail in its artifact's folder, and the mark that making it failed. The name changes with the
// photo it shows, and sweep removes the old ones: thumb-v<N> (0.29: a photo leads before a video) can be of the
// video, thumb2-v<N> (0.35: the entry or first photo by order, LeadImage) of image-2. The page asks with k=3
// (internal/server/ui/js), so browsers don't show their old copies either.
// A board's are named apart: a thumb3 of one, made before it led with the first picture it shows, may be of a file
// it doesn't.
const thumbFile, thumbFailed = "thumb3-v%d.jpg", "thumb3-v%d.failed"
const boardThumbFile, boardThumbFailed = "thumb3b-v%d.jpg", "thumb3b-v%d.failed"

// The image files the list may lead with (kind() in internal/server/ui/js): true for those Go reads for a
// thumbnail
var thumbImage = map[string]bool{".png": true, ".jpg": true, ".jpeg": true, ".gif": true,
	".webp": false, ".svg": false, ".heic": false, ".heif": false, ".avif": false}

// imageThumb makes a 176px square JPEG of the image file in: its middle, each pixel the average of those it
// covers, on white (a JPEG has no transparency), turned upright as its EXIF says. Go's own decoders: no ffmpeg
// or ImageIO for uploaded photos.
func imageThumb(in string) ([]byte, error) {
	f, err := os.Open(in)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	cfg, format, err := image.DecodeConfig(f)
	if err != nil {
		return nil, err
	}
	if cfg.Width*cfg.Height > videoMaxPixels || decodeBytes(cfg, format, f) > thumbMaxBytes {
		return nil, fmt.Errorf("%dx%d is too big", cfg.Width, cfg.Height)
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}
	src, _, err := image.Decode(f)
	if err != nil {
		return nil, err
	}
	head := make([]byte, 128<<10)
	k, _ := f.ReadAt(head, 0)
	turn := jpegOrientation(head[:k])
	const n = 176
	r := src.Bounds()
	side := min(r.Dx(), r.Dy())
	x0, y0 := r.Min.X+(r.Dx()-side)/2, r.Min.Y+(r.Dy()-side)/2
	dst := image.NewRGBA(image.Rect(0, 0, n, n))
	for y := range n {
		for x := range n {
			// The cell of the stored square this one shows upright (a camera stores a photo as its sensor
			// saw it and says how to turn it; browsers turn the original, so the thumbnail must too)
			u, v := x, y
			switch turn {
			case 2:
				u = n - 1 - x
			case 3:
				u, v = n-1-x, n-1-y
			case 4:
				v = n - 1 - y
			case 5:
				u, v = y, x
			case 6:
				u, v = y, n-1-x
			case 7:
				u, v = n-1-y, n-1-x
			case 8:
				u, v = n-1-y, x
			}
			// The source pixels it covers (at least one: a small image is enlarged)
			sx0, sy0 := x0+u*side/n, y0+v*side/n
			sx1, sy1 := max(x0+(u+1)*side/n, sx0+1), max(y0+(v+1)*side/n, sy0+1)
			var cr, cg, cb, ca, c uint64
			for sy := sy0; sy < sy1; sy++ {
				for sx := sx0; sx < sx1; sx++ {
					pr, pg, pb, pa := src.At(sx, sy).RGBA()
					cr, cg, cb, ca, c = cr+uint64(pr), cg+uint64(pg), cb+uint64(pb), ca+uint64(pa), c+1
				}
			}
			white := 0xffff - ca/c // RGBA() is premultiplied: what's see-through shows the white under it
			dst.Set(x, y, color.RGBA64{uint16(cr/c + white), uint16(cg/c + white), uint16(cb/c + white), 0xffff})
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, dst, &jpeg.Options{Quality: 85}); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// pageThumb draws the HTML page in as Quick Look does (qlmanage, macOS's: no JavaScript) and makes imageThumb's
// square of it. Anyone on the tailnet can publish a page, and Quick Look would draw the Mac's own files into it
// (file:// in an iframe, an img, CSS…): it draws a copy that loads nothing, a CSP before all of it (its own
// styles, and images and fonts in it as data:), with no http-equiv of its own (a refresh would go elsewhere).
// One drawn in one color (empty, or made by its scripts) is none: the kind's icon says more.
func pageThumb(ctx context.Context, in string) ([]byte, error) {
	ql, err := exec.LookPath("qlmanage")
	if err != nil {
		return nil, err
	}
	if fi, err := os.Stat(in); err != nil || fi.Size() > pageThumbMax {
		return nil, fmt.Errorf("a page over %d MB, or none: %v", pageThumbMax>>20, err)
	}
	src, err := os.ReadFile(in)
	if err != nil {
		return nil, err
	}
	tmp, err := os.MkdirTemp("", "artitail-page-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmp)
	// UTF-8 only, said before all of the page's own: one read as another charset (said by the page, or by a
	// UTF-16 BOM) could make the CSP after it text, not a tag (an ESC $B in the doctype, in ISO-2022-JP)
	if !utf8.Valid(src) {
		return nil, errors.New("a page not in UTF-8")
	}
	head := `<meta charset="utf-8">` + pageCSP
	src = equiv(src)
	at := 0 // after its doctype: before it, the page would be drawn in quirks mode
	if m := reDoctype.FindIndex(src); m != nil {
		at = m[1]
	}
	page := filepath.Join(tmp, "page.html")
	if err := os.WriteFile(page, slices.Concat(src[:at], []byte(head), src[at:]), 0o600); err != nil {
		return nil, err
	}
	run, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	if out, err := exec.CommandContext(run, ql, "-t", "-s", "800", "-o", tmp, page).CombinedOutput(); err != nil {
		return nil, fmt.Errorf("%v: %s", err, out)
	}
	b, err := imageThumb(page + ".png") // none: qlmanage drew nothing
	if err != nil {
		return nil, err
	}
	img, err := jpeg.Decode(bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	r0, g0, b0, _ := img.At(0, 0).RGBA()
	for y := range img.Bounds().Dy() {
		for x := range img.Bounds().Dx() {
			if r, g, bl, _ := img.At(x, y).RGBA(); max(r, r0)-min(r, r0)+max(g, g0)-min(g, g0)+max(bl, b0)-min(bl, b0) > 0x1800 {
				return b, nil
			}
		}
	}
	return nil, errors.New("a page drawn in one color")
}

// pdfCover draws the PDF in's first page as Quick Look does (qlmanage, macOS's), 640px at most on a side, on white.
// Only a file that says it is a PDF (%PDF- in its first KB) and isn't huge: Quick Look hangs till killed on
// another file named .pdf, and covers are made one at a time.
func pdfCover(ctx context.Context, in string) ([]byte, error) {
	ql, err := exec.LookPath("qlmanage")
	if err != nil {
		return nil, err
	}
	pf, err := os.Open(in)
	if err != nil {
		return nil, err
	}
	head := make([]byte, 1024)
	n, _ := io.ReadFull(pf, head)
	fi, serr := pf.Stat()
	pf.Close()
	if serr != nil || fi.Size() > pdfCoverMax || !bytes.Contains(head[:n], []byte("%PDF-")) {
		return nil, fmt.Errorf("not a PDF, or over %d MB", pdfCoverMax>>20)
	}
	tmp, err := os.MkdirTemp("", "artitail-pdf-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmp)
	run, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	if out, err := exec.CommandContext(run, ql, "-t", "-s", "640", "-o", tmp, in).CombinedOutput(); err != nil {
		return nil, fmt.Errorf("%v: %s", err, out)
	}
	pngs, _ := filepath.Glob(filepath.Join(tmp, "*.png"))
	if len(pngs) != 1 {
		return nil, errors.New("Quick Look drew nothing")
	}
	f, err := os.Open(pngs[0])
	if err != nil {
		return nil, err
	}
	defer f.Close()
	src, _, err := image.Decode(f)
	if err != nil {
		return nil, err
	}
	dst := image.NewRGBA(src.Bounds())
	draw.Draw(dst, dst.Bounds(), image.White, image.Point{}, draw.Src)
	draw.Draw(dst, dst.Bounds(), src, src.Bounds().Min, draw.Over)
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, dst, &jpeg.Options{Quality: 85}); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// The largest PDF drawn
const pdfCoverMax = 512 << 20

// The largest page drawn: read whole, as Quick Look would
const pageThumbMax = 8 << 20

const pageCSP = `<meta http-equiv="Content-Security-Policy" content="default-src 'none'; style-src 'unsafe-inline'; img-src data:; font-src data:">`

var reEquiv = regexp.MustCompile(`(?i)http-equiv`)
var reDoctype = regexp.MustCompile(`(?i)^\x{FEFF}?\s*<!doctype[^>]*>`) // after a BOM too

// equiv makes the page's own http-equiv inert (a refresh, a policy; its charset is said before it)
func equiv(src []byte) []byte { return reEquiv.ReplaceAll(src, []byte("data-equiv")) }

// The most memory decoding one photo for its thumbnail may take: 64M pixels of RGBA. One that needs more (16-bit
// or progressive, and large) gets none: the list shows the file itself. (Thumb decodes one at a time.)
var thumbMaxBytes int64 = 256 << 20

// decodeBytes estimates the memory Go's decoder takes for the image in f: its pixels times the bytes each takes,
// by its color model (YCbCr as if not subsampled), plus a progressive JPEG's coefficients, all kept until the
// end (4 bytes a pixel for each component). A gray PNG as if a tRNS chunk made it NRGBA (the header doesn't
// say), and an interlaced one twice (each pass is decoded on its own first). A model it doesn't know: too much.
func decodeBytes(cfg image.Config, format string, f io.ReaderAt) int64 {
	var px, comps int64
	if _, ok := cfg.ColorModel.(color.Palette); ok {
		px = 1
	} else {
		switch cfg.ColorModel {
		case color.GrayModel, color.AlphaModel:
			px, comps = 1, 1
		case color.Gray16Model, color.Alpha16Model:
			px = 2
		case color.YCbCrModel:
			px, comps = 3, 3
		case color.CMYKModel:
			px, comps = 4, 4
		case color.RGBAModel, color.NRGBAModel:
			px = 4
		case color.RGBA64Model, color.NRGBA64Model:
			px = 8
		default:
			return math.MaxInt64
		}
	}
	if format == "jpeg" && !jpegBaseline(f) {
		px += 4 * comps
	}
	if format == "png" {
		var h [29]byte // signature, then the IHDR chunk
		if _, err := f.ReadAt(h[:], 0); err != nil {
			return math.MaxInt64
		}
		if h[25] == 0 { // gray: NRGBA (16-bit: NRGBA64) with a tRNS chunk
			px *= 4
		}
		if h[28] != 0 {
			px *= 2
		}
	}
	return int64(cfg.Width) * int64(cfg.Height) * px
}

// jpegBaseline says whether the JPEG in f is a baseline one (SOF0 or SOF1), walking its segments as Go's decoder
// does. Anything else, or anything unusual before the frame header (fill bytes, say), counts as progressive.
func jpegBaseline(f io.ReaderAt) bool {
	var h [4]byte
	for off := int64(2); ; {
		if _, err := f.ReadAt(h[:], off); err != nil || h[0] != 0xFF {
			return false
		}
		switch m := h[1]; {
		case m == 0xC0 || m == 0xC1:
			return true
		case m >= 0xC2 && m <= 0xCF && m != 0xC4 && m != 0xC8 && m != 0xCC, m == 0xDA, m == 0xFF, m == 0, m == 1, m >= 0xD0 && m <= 0xD9:
			return false // another frame, the image data, or a marker without a length
		}
		off += 2 + int64(binary.BigEndian.Uint16(h[2:]))
	}
}

// jpegOrientation returns the EXIF orientation (1–8) in b, the start of a JPEG file: 1 (show as stored) when it
// has none, or b is something else.
func jpegOrientation(b []byte) int {
	if !bytes.HasPrefix(b, []byte{0xFF, 0xD8}) {
		return 1
	}
	for i := 2; i+4 <= len(b) && b[i] == 0xFF; {
		marker, size := b[i+1], int(binary.BigEndian.Uint16(b[i+2:]))
		if marker == 0xDA || size < 2 || i+2+size > len(b) { // the image data: no metadata after it
			return 1
		}
		seg := b[i+4 : i+2+size]
		i += 2 + size
		if marker != 0xE1 || !bytes.HasPrefix(seg, []byte("Exif\x00\x00")) || len(seg) < 14 {
			continue
		}
		t := seg[6:] // TIFF: byte order, 42, then where the first list of tags is
		var bo binary.ByteOrder = binary.BigEndian
		if string(t[:2]) == "II" {
			bo = binary.LittleEndian
		}
		ifd := int(bo.Uint32(t[4:]))
		if ifd < 8 || ifd+2 > len(t) {
			return 1
		}
		for e := ifd + 2; e+12 <= len(t) && e < ifd+2+12*int(bo.Uint16(t[ifd:])); e += 12 {
			if bo.Uint16(t[e:]) == 0x0112 { // Orientation, a SHORT kept in the entry
				if o := int(bo.Uint16(t[e+8:])); o >= 1 && o <= 8 {
					return o
				}
				return 1
			}
		}
		return 1
	}
	return 1
}

// LeadImage is the index in v.Files of the image version v of artifact id leads with, in its row and thumbnail: its
// entry if that is one (the photo the viewer opens on), else the first; a board's, the first picture it shows (in
// its nodes' order), not one of its files it doesn't. -1: none.
func (s *Store) LeadImage(id string, v VersionInfo) int {
	isImage := func(f string) bool { _, ok := thumbImage[strings.ToLower(path.Ext(f))]; return ok }
	if IsBoard(v.Entry) {
		if !slices.ContainsFunc(v.Files, isImage) { // nothing to read it for
			return -1
		}
		shows, _ := checkBoard(filepath.Join(s.dir, id, fmt.Sprintf("v%d", v.Version), filepath.FromSlash(v.Entry)))
		for _, f := range shows {
			if i := slices.IndexFunc(v.Files, func(g string) bool { return FoldName(g) == FoldName(f) }); i >= 0 && isImage(v.Files[i]) {
				return i
			}
		}
		return -1
	}
	if i := slices.Index(v.Files, v.Entry); i >= 0 && isImage(v.Entry) {
		return i
	}
	return slices.IndexFunc(v.Files, isImage)
}
