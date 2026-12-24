package store

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"hash/crc32"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// A photo stored turned, with an EXIF orientation that says how to show it (a phone held upright), gets an
// upright thumbnail, as browsers show the photo itself.
func TestImageThumbUpright(t *testing.T) {
	s := newTestStore(t)
	img := image.NewRGBA(image.Rect(0, 0, 300, 300)) // stored: red top left, green top right, the rest blue
	for x := range 300 {
		for y := range 300 {
			c := color.RGBA{0, 0, 255, 255}
			if y < 150 && x < 150 {
				c = color.RGBA{255, 0, 0, 255}
			} else if y < 150 {
				c = color.RGBA{0, 255, 0, 255}
			}
			img.Set(x, y, c)
		}
	}
	var stored bytes.Buffer
	jpeg.Encode(&stored, img, nil)
	b := stored.String()
	at := map[string]image.Point{"TL": {40, 40}, "TR": {136, 40}, "BL": {40, 136}, "BR": {136, 136}}
	// For each orientation: where the stored top left (red) and top right (green) show
	for o, want := range map[byte][2]string{1: {"TL", "TR"}, 2: {"TR", "TL"}, 3: {"BR", "BL"}, 4: {"BL", "BR"},
		5: {"TL", "BL"}, 6: {"TR", "BR"}, 7: {"BR", "TR"}, 8: {"BL", "TL"}} {
		// An APP1 Exif segment right after the start: big-endian TIFF, one tag, Orientation o
		tiff := "MM\x00\x2a\x00\x00\x00\x08\x00\x01\x01\x12\x00\x03\x00\x00\x00\x01\x00" + string([]byte{o}) + "\x00\x00\x00\x00\x00\x00"
		app1 := "\xFF\xE1\x00" + string([]byte{byte(2 + 6 + len(tiff))}) + "Exif\x00\x00" + tiff
		m := publish(t, s, "", map[string]string{"p.jpg": b[:2] + app1 + b[2:]})
		p, err := s.Thumb(context.Background(), m.ID, 1)
		if err != nil {
			t.Fatal(err)
		}
		f, err := os.Open(p)
		if err != nil {
			t.Fatal(err)
		}
		got, err := jpeg.Decode(f)
		f.Close()
		if err != nil {
			t.Fatal(err)
		}
		r, _, _, _ := got.At(at[want[0]].X, at[want[0]].Y).RGBA()
		_, g, _, _ := got.At(at[want[1]].X, at[want[1]].Y).RGBA()
		if r>>8 < 200 || g>>8 < 200 {
			t.Errorf("orientation %d: red at %s %d, green at %s %d", o, want[0], r>>8, want[1], g>>8)
		}
	}
	// Little-endian (most cameras but Apple's); none; cut short
	if jpegOrientation([]byte("\xFF\xD8\xFF\xE1\x00\x22Exif\x00\x00II\x2a\x00\x08\x00\x00\x00\x01\x00"+"\x12\x01\x03\x00\x01\x00\x00\x00\x06\x00\x00\x00"+"\x00\x00\x00\x00")) != 6 ||
		jpegOrientation([]byte(b)) != 1 || jpegOrientation([]byte(b[:2]+"\xFF\xE1\x00\x22Exif\x00\x00MM")) != 1 {
		t.Error("orientation of a JPEG without one")
	}
}

// A failure is tried again after thumbRetry (ffmpeg installed or upgraded, or a busy Mac ran out of time).
func TestThumbFailureRetried(t *testing.T) {
	toolOrSkip(t, "ffmpeg")
	s := newTestStore(t)
	m := publish(t, s, "", map[string]string{"broken.mp4": "not a video"})
	s.Thumb(context.Background(), m.ID, 1)
	failed := filepath.Join(s.dir, m.ID, "thumb3-v1.failed")
	old := time.Now().Add(-thumbRetry - time.Minute)
	os.Chtimes(failed, old, old)
	s.Thumb(context.Background(), m.ID, 1)
	if fi, err := os.Stat(failed); err != nil || !fi.ModTime().After(old.Add(time.Minute)) {
		t.Errorf("not tried again: %v", err)
	}
}

// Only the decoders phones and common tools need run, on frames of a sane size: anything else gets no
// thumbnail (the list then shows the video itself). An audio track (not decoded) doesn't get in the way.
func TestThumbDecoders(t *testing.T) {
	ffmpeg := toolOrSkip(t, "ffmpeg")
	dir := t.TempDir()
	// clip encodes a 1 s 64×36 video with sound, with the first of these encoder settings this ffmpeg has
	clip := func(name string, tries ...[]string) string {
		out := filepath.Join(dir, name)
		for _, enc := range tries {
			args := append([]string{"-loglevel", "error", "-y", "-f", "lavfi", "-i", "color=c=red:s=64x36:d=1",
				"-f", "lavfi", "-i", "sine=d=1", "-shortest"}, enc...)
			if exec.Command(ffmpeg, append(args, out)...).Run() == nil {
				b, _ := os.ReadFile(out)
				return string(b)
			}
		}
		return ""
	}
	s := newTestStore(t)
	thumb := func(name, data string) int {
		m := publish(t, s, "", map[string]string{name: data})
		return thumbCode(s, m.ID)
	}
	h264 := clip("h264.mp4", []string{"-c:v", "libx264", "-pix_fmt", "yuv420p", "-c:a", "aac"})
	for _, c := range []struct {
		name, data string
		want       int
	}{
		{"phone.mp4", h264, 200},
		{"phone.mov", clip("hevc.mov", []string{"-c:v", "libx265", "-tag:v", "hvc1", "-pix_fmt", "yuv420p", "-c:a", "aac"},
			[]string{"-c:v", "hevc_videotoolbox", "-tag:v", "hvc1", "-c:a", "aac"}), 200},
		{"anim.mov", clip("qtrle.mov", []string{"-c:v", "qtrle", "-c:a", "aac"}), 404}, // QuickTime Animation: not listed
	} {
		if c.data == "" {
			if os.Getenv("ARTITAIL_STRICT") != "" { // as toolOrSkip in internal/server
				t.Errorf("%s: this ffmpeg can't make one (ARTITAIL_STRICT is set)", c.name)
			}
			t.Logf("%s: this ffmpeg can't make one", c.name)
			continue
		}
		if got := thumb(c.name, c.data); got != c.want {
			t.Errorf("%s: %d, want %d", c.name, got, c.want)
		}
	}
	defer func(n int) { videoMaxPixels = n }(videoMaxPixels)
	videoMaxPixels = 64*36 - 1
	if h264 != "" && thumb("big.mp4", h264) != 404 {
		t.Error("a frame over the pixel limit was decoded")
	}
}

// A photo whose decoding would take more memory than thumbMaxBytes (bytes per pixel by its kind) gets no
// thumbnail: the list shows the file itself. 16-bit takes twice what 8-bit does, a progressive JPEG more still.
func TestImageThumbMemoryBound(t *testing.T) {
	s := newTestStore(t)
	defer func(n int64) { thumbMaxBytes = n }(thumbMaxBytes)
	thumbMaxBytes = 60_000 // 100×100: 40,000 bytes in 8 bits, 80,000 in 16
	enc := func(img image.Image) string { var b bytes.Buffer; png.Encode(&b, img); return b.String() }
	eight, sixteen := image.NewNRGBA(image.Rect(0, 0, 100, 100)), image.NewRGBA64(image.Rect(0, 0, 100, 100))
	for name, c := range map[string]struct {
		data string
		want int
	}{"8-bit.png": {enc(eight), 200}, "16-bit.png": {enc(sixteen), 404}} {
		m := publish(t, s, "", map[string]string{name: c.data})
		if got := thumbCode(s, m.ID); got != c.want {
			t.Errorf("%s: %d, want %d", name, got, c.want)
		}
	}

	var j bytes.Buffer
	jpeg.Encode(&j, image.NewGray(image.Rect(0, 0, 100, 100)), nil)
	base := j.Bytes()
	sof := bytes.Index(base, []byte{0xFF, 0xC0})
	prog := bytes.Clone(base)
	prog[sof+1] = 0xC2
	fill := slices.Concat(base[:sof], []byte{0xFF}, base[sof:]) // a fill byte before the frame header
	cfg := image.Config{ColorModel: color.GrayModel, Width: 100, Height: 100}
	for name, c := range map[string]struct {
		b    []byte
		want int64
	}{"baseline": {base, 10_000}, "progressive": {prog, 50_000}, "fill byte": {fill, 50_000}} {
		if got := decodeBytes(cfg, "jpeg", bytes.NewReader(c.b)); got != c.want {
			t.Errorf("%s: %d bytes, want %d", name, got, c.want)
		}
	}

	// A gray PNG with a tRNS chunk (one shade see-through) decodes as NRGBA, though DecodeConfig says gray
	var g, g16 bytes.Buffer
	png.Encode(&g, image.NewGray(image.Rect(0, 0, 100, 100)))
	png.Encode(&g16, image.NewGray16(image.Rect(0, 0, 100, 100)))
	idat := bytes.Index(g.Bytes(), []byte("IDAT")) - 4
	trns := []byte{0, 0, 0, 2, 't', 'R', 'N', 'S', 0, 0}
	trns = binary.BigEndian.AppendUint32(trns, crc32.ChecksumIEEE(trns[4:]))
	if img, _, err := image.Decode(bytes.NewReader(slices.Concat(g.Bytes()[:idat], trns, g.Bytes()[idat:]))); err != nil {
		t.Error(err)
	} else if _, ok := img.(*image.NRGBA); !ok {
		t.Errorf("gray with tRNS decoded as %T", img)
	}
	interlaced := bytes.Clone(g.Bytes())
	interlaced[28] = 1
	for name, c := range map[string]struct {
		b    []byte
		cm   color.Model
		want int64
	}{"gray": {g.Bytes(), color.GrayModel, 40_000}, "gray16": {g16.Bytes(), color.Gray16Model, 80_000}, "interlaced gray": {interlaced, color.GrayModel, 80_000}} {
		if got := decodeBytes(image.Config{ColorModel: c.cm, Width: 100, Height: 100}, "png", bytes.NewReader(c.b)); got != c.want {
			t.Errorf("%s: %d bytes, want %d", name, got, c.want)
		}
	}
}

// ffmpeg that exits 0 and writes nothing (past the end, with some versions) gives no frame, not an empty image.
func TestVideoFrameEmpty(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "ffmpeg"), []byte("#!/bin/sh\nexit 0\n"), 0o755)
	t.Setenv("PATH", dir)
	if b, err := videoFrame(context.Background(), "x.mp4", "mov", 1, "null"); err == nil || b != nil {
		t.Errorf("%d bytes, %v", len(b), err)
	}
}

// A client that gave up must not wait for the ffmpeg slot. (Was part of server's TestRound3Regressions.)
func TestCanceledThumbNotQueued(t *testing.T) {
	s := newTestStore(t)
	thumbSem <- struct{}{}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	done := make(chan struct{})
	go func() {
		m, _ := s.Publish(&Meta{CreatedBy: "local"}, func(put func(string, io.Reader) error) error {
			return put("v.mp4", strings.NewReader("x"))
		})
		if m != nil {
			s.Thumb(ctx, m.ID, 1)
		}
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Error("canceled thumbnail request queued behind the ffmpeg slot")
	}
	<-thumbSem
}

// An HTML page's thumbnail is the page as drawn, its own styles and data: images in it, and nothing of the Mac's
// files it names (file:// in an img, an iframe, a refresh): anyone on the tailnet can publish a page.
// A page's own http-equiv is made inert, its charset too (UTF-8 is said before it)
func TestEquiv(t *testing.T) {
	for in, want := range map[string]string{
		`<meta http-equiv="Content-Type" content="text/html; charset=Shift_JIS">`: `<meta data-equiv="Content-Type" content="text/html; charset=Shift_JIS">`,
		`<meta HTTP-EQUIV = 'content-type' content="x">`:                          `<meta data-equiv = 'content-type' content="x">`,
		`<meta http-equiv="refresh" content="0;url=file:///x">`:                   `<meta data-equiv="refresh" content="0;url=file:///x">`,
		`<meta http-equiv="&#99;ontent-type" content="0">`:                        `<meta data-equiv="&#99;ontent-type" content="0">`,
		`<meta http-equiv="content-type-x"><meta http-equiv>`:                     `<meta data-equiv="content-type-x"><meta data-equiv>`,
	} {
		if got := string(equiv([]byte(in))); got != want {
			t.Errorf("%s: %s", in, got)
		}
	}
}

func TestPageThumb(t *testing.T) {
	toolOrSkip(t, "qlmanage") // macOS's
	pngOf := func(c color.Color) []byte {
		img := image.NewRGBA(image.Rect(0, 0, 64, 64))
		for i := range 64 * 64 {
			img.Set(i%64, i/64, c)
		}
		var b bytes.Buffer
		png.Encode(&b, img)
		return b.Bytes()
	}
	red := filepath.Join(t.TempDir(), "red.png") // a file of the Mac's, outside the store
	os.WriteFile(red, pngOf(color.RGBA{255, 0, 0, 255}), 0o600)
	os.WriteFile(red+".html", []byte(`<body style="background:red">`), 0o600)
	full := `style="position:fixed;left:0;top:0;width:100%;height:100%"`
	mark := `<p style="position:fixed;bottom:0;left:0;margin:0;background:#fff;color:#000">文</p>` // not all one color
	s := newTestStore(t)
	for page, want := range map[string]color.RGBA{
		`<meta http-equiv="refresh" content="0;url=file://` + red + `.html"><style>body{background:#00f}</style><img ` + full + ` src="file://` + red + `"><iframe ` + full + ` src="file://` + red + `.html"></iframe>`: {0, 0, 255, 255},
		`<style>body{background:#00f}</style><span style="position:fixed;right:0;top:0;bottom:0;font-size:400px;background:#0f0;color:#0f0">あ</span>`:                                                                    {0, 0, 255, 255}, // UTF-8 not said: あ, narrower than ã and two more (Latin-1)
		`<script>document.write("made by a script")</script><style>p{display:none}</style>`:                                                                                                                              {},               // drawn white: none
		`<img ` + full + ` src="data:image/png;base64,` + base64.StdEncoding.EncodeToString(pngOf(color.RGBA{0, 255, 0, 255})) + `">`:                                                                                    {0, 255, 0, 255},
		`<!DOCTYPE html><style>body{background:#00f}</style><div style="height:100%;background:#0f0"></div>`:                                                                                                             {0, 0, 255, 255}, // drawn as a standard page: no height (in quirks mode, the whole of it)
		"\ufeff" + `<!doctype html><style>body{background:#00f}</style><div style="height:100%;background:#0f0"></div>`:                                                                                                  {0, 0, 255, 255},
		// Read as ISO-2022-JP, the ESC $B in the doctype would make the CSP after it two-byte text, not a tag
		"<!doctype html\x1b$B>\x1b(B><meta charset=\"iso-2022-jp\"><style>body{background:#00f}</style><iframe " + full + ` src="file://` + red + `.html"></iframe>`:                                                {0, 0, 255, 255},
		"<!doctype html\x1b$B>\x1b(B><meta http-equiv=\"content-type\" content=\"text/html; charset=iso-2022-jp\"><style>body{background:#00f}</style><iframe " + full + ` src="file://` + red + `.html"></iframe>`: {0, 0, 255, 255},
		"<!doctype html\x1b$B>\x1b(B><meta charset=\"iso-2022-jp\"><iframe " + full + ` src="file://` + red + `.html"></iframe>` + "\xff":                                                                           {}, // not UTF-8: none
	} {
		m := publish(t, s, "", map[string]string{"index.html": page + mark})
		p, err := s.Thumb(context.Background(), m.ID, 1)
		if (err != nil) != (want == color.RGBA{}) {
			t.Fatalf("%.60s…: %v", page, err)
		} else if err != nil {
			continue
		}
		f, _ := os.Open(p)
		got, err := jpeg.Decode(f)
		f.Close()
		if err != nil {
			t.Fatal(err)
		}
		r, g, b, _ := got.At(88, 88).RGBA()
		if d := func(x uint32, y uint8) int { return int(x>>8) - int(y) }; max(d(r, want.R), d(g, want.G), d(b, want.B), -d(r, want.R), -d(g, want.G), -d(b, want.B)) > 40 {
			t.Errorf("%.60s…: %d %d %d, want %v", page, r>>8, g>>8, b>>8, want)
		}
	}
	// A client that gives up doesn't stop it: it's drawn to the end, and one that failed isn't drawn again. Each
	// asks with its own 50 ms, to be let in (one already gone isn't queued)
	gone := func() context.Context {
		ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
		t.Cleanup(cancel)
		return ctx
	}
	white := publish(t, s, "", map[string]string{"index.html": "<p>"})
	if _, err := s.Thumb(gone(), white.ID, 1); err != ErrNotFound {
		t.Errorf("a page drawn in one color: %v", err)
	}
	if _, err := os.Stat(filepath.Join(s.dir, white.ID, fmt.Sprintf(thumbFailed, 1))); err != nil {
		t.Error("its failure isn't kept:", err)
	}
	blue := publish(t, s, "", map[string]string{"index.html": `<style>body{background:#00f}</style>` + mark})
	if _, err := s.Thumb(gone(), blue.ID, 1); err != nil {
		t.Error("a page drawn after its client went:", err)
	}

	big := publish(t, s, "", map[string]string{"index.html": "<h1>big</h1>" + strings.Repeat(" ", pageThumbMax)})
	if _, err := s.Thumb(context.Background(), big.ID, 1); err == nil {
		t.Error("a page over pageThumbMax was drawn")
	}
}

// A PDF on a board gets its first page as a cover, uncut; a file not in the version, or of another kind, none.
// Deleting the version takes its covers.
func TestCover(t *testing.T) {
	toolOrSkip(t, "qlmanage") // macOS's
	pdf := "%PDF-1.4\n1 0 obj <</Type/Catalog/Pages 2 0 R>> endobj\n2 0 obj <</Type/Pages/Kids[3 0 R]/Count 1>> endobj\n" +
		"3 0 obj <</Type/Page/Parent 2 0 R/MediaBox[0 0 200 300]/Contents 4 0 R>> endobj\n" +
		"4 0 obj <</Length 26>> stream\n1 0 0 rg 0 0 200 300 re f\nendstream endobj\ntrailer <</Root 1 0 R>>\n%%EOF\n"
	s := newTestStore(t)
	m := publish(t, s, "", map[string]string{"b.canvas": `{"nodes":[]}`, "files/0123456789abcdef/r.pdf": pdf, "n.txt": "x"})
	m = publish(t, s, m.ID, map[string]string{"b.canvas": `{"nodes":[]}`})
	ctx := context.Background()
	p, err := s.Cover(ctx, m.ID, 1, "files/0123456789abcdef/r.pdf")
	if err != nil {
		t.Fatal(err)
	}
	f, _ := os.Open(p)
	img, err := jpeg.Decode(f)
	f.Close()
	if err != nil {
		t.Fatal(err)
	}
	b := img.Bounds()
	if b.Dy() != 640 || b.Dx() < 400 || b.Dx() > 450 {
		t.Errorf("%v: the page as it is, 640 high", b)
	}
	if r, g, bl, _ := img.At(b.Dx()/2, b.Dy()/2).RGBA(); r < 0xd000 || g > 0x3000 || bl > 0x3000 {
		t.Errorf("middle %x %x %x: not the page's red", r, g, bl)
	}
	if q, err := s.Cover(ctx, m.ID, 1, "files/0123456789abcdef/r.pdf"); q != p || err != nil {
		t.Errorf("made again: %q %v", q, err)
	}
	for _, c := range []struct {
		v int
		f string
	}{{1, "n.txt"}, {1, "gone.pdf"}, {1, "../r.pdf"}, {2, "files/0123456789abcdef/r.pdf"}, {9, "files/0123456789abcdef/r.pdf"}} {
		if _, err := s.Cover(ctx, m.ID, c.v, c.f); !errors.Is(err, ErrNotFound) {
			t.Errorf("v%d %q: %v", c.v, c.f, err)
		}
	}
	// Kept in the next version (as a board's save keeps its files): the same cover, not drawn again
	c := publish(t, s, "", map[string]string{"b.canvas": `{"nodes":[]}`, "files/0123456789abcdef/r.pdf": pdf})
	p1, err := s.Cover(ctx, c.ID, 1, "files/0123456789abcdef/r.pdf")
	if err != nil {
		t.Fatal(err)
	}
	m2, err := s.Publish(&Meta{ID: c.ID, CreatedBy: "local", KeepFiles: true}, func(put func(string, io.Reader) error) error {
		return put("b.canvas", strings.NewReader(`{"nodes":[{"id":"x","type":"text","text":"x","x":0,"y":0,"width":10,"height":10}]}`))
	})
	if err != nil {
		t.Fatal(err)
	}
	q, err := s.Cover(ctx, c.ID, m2.Version, "files/0123456789abcdef/r.pdf")
	a, _ := os.Stat(p1)
	b2, _ := os.Stat(q)
	if err != nil || q == p1 || !os.SameFile(a, b2) {
		t.Errorf("v%d: %q %v, not v1's cover linked", m2.Version, q, err)
	}
	// Not a PDF, though named one: no Quick Look (it would hang till killed, holding the one slot)
	fake := publish(t, s, "", map[string]string{"x.pdf": "<html>not a pdf</html>"})
	start := time.Now()
	if _, err := s.Cover(ctx, fake.ID, 1, "x.pdf"); !errors.Is(err, ErrNotFound) || time.Since(start) > 2*time.Second {
		t.Errorf("a fake PDF: %v after %v", err, time.Since(start))
	}
	// Kept in the next version: its .failed with it (one that hangs Quick Look isn't tried again on each save)
	f2, err := s.Publish(&Meta{ID: fake.ID, CreatedBy: "local", KeepFiles: true}, func(put func(string, io.Reader) error) error {
		return put("y.txt", strings.NewReader("y"))
	})
	if err != nil {
		t.Fatal(err)
	}
	s.Cover(ctx, fake.ID, f2.Version, "x.pdf")
	failed := func(v int) os.FileInfo {
		h := sha256.Sum256([]byte("x.pdf"))
		fi, _ := os.Stat(filepath.Join(s.dir, fake.ID, fmt.Sprintf(coverDir, v), hex.EncodeToString(h[:8])+".failed"))
		return fi
	}
	if a, b := failed(1), failed(f2.Version); a == nil || b == nil || !os.SameFile(a, b) {
		t.Errorf("v%d: v1's .failed not linked", f2.Version)
	}
	if n, old := versionOf("covers-v1"); n != 1 || old {
		t.Errorf("covers-v1: %d %v (swept as its version's)", n, old)
	}
	if _, err := s.DeleteVersion(m.ID, 1); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Dir(p)); !os.IsNotExist(err) {
		t.Errorf("the deleted version's covers stay: %v", err)
	}
}

// A picture a power cut left empty isn't given for good: it is made again
func TestEmptyThumbMadeAgain(t *testing.T) {
	s := newTestStore(t)
	m := publish(t, s, "", map[string]string{"a.txt": "x"})
	made := 0
	pic := func(context.Context) ([]byte, error) { made++; return []byte("jpeg"), nil }
	get := func() string {
		p, err := s.cached(t.Context(), m.ID, 1, "thumb3-v1.jpg", "thumb3-v1.failed", pic, "")
		if err != nil {
			t.Fatal(err)
		}
		b, _ := os.ReadFile(p)
		return string(b)
	}
	if err := os.WriteFile(filepath.Join(s.dir, m.ID, "thumb3-v1.jpg"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if a, b := get(), get(); a != "jpeg" || b != "jpeg" || made != 1 {
		t.Errorf("%q %q, made %d times", a, b, made)
	}
}
