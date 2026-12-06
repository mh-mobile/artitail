package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"hash/crc32"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestVideoThumb(t *testing.T) {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg not installed")
	}
	clip := filepath.Join(t.TempDir(), "x.mp4")
	if b, err := exec.Command(ffmpeg, "-loglevel", "error", "-f", "lavfi", "-i", "color=c=red:s=64x36:d=1", "-pix_fmt", "yuv420p", clip).CombinedOutput(); err != nil {
		t.Fatalf("fixture: %v %s", err, b)
	}
	data, _ := os.ReadFile(clip)
	a, app, _ := newTestApp(t)
	publish := func(name, content string) string {
		body, ct := multipartBody(t, nil, map[string]string{name: content})
		rec := post(app, body, ct)
		var out struct{ Artifact Meta }
		json.Unmarshal(rec.Body.Bytes(), &out)
		return out.Artifact.ID
	}
	get := func(url string) *httptest.ResponseRecorder {
		rr := httptest.NewRecorder()
		app.ServeHTTP(rr, httptest.NewRequest("GET", url, nil))
		return rr
	}
	id := publish("clip.mp4", string(data))
	rr := get("/api/artifacts/" + id + "/thumb?v=1")
	if rr.Code != 200 || rr.Header().Get("Content-Type") != "image/jpeg" || !strings.Contains(rr.Header().Get("Cache-Control"), "immutable") {
		t.Fatalf("thumb: %d %v %s", rr.Code, rr.Header(), rr.Body)
	}
	st1, _ := os.Stat(filepath.Join(a.store.dir, id, "thumb2-v1.jpg"))
	get("/api/artifacts/" + id + "/thumb?v=1")
	st2, _ := os.Stat(filepath.Join(a.store.dir, id, "thumb2-v1.jpg"))
	if st1 == nil || !st1.ModTime().Equal(st2.ModTime()) {
		t.Fatal("thumb regenerated instead of reused")
	}
	for _, url := range []string{"/api/artifacts/" + id + "/thumb", "/api/artifacts/" + id + "/thumb?v=2", "/api/artifacts/" + publish("index.html", "x") + "/thumb?v=1"} {
		if rr := get(url); rr.Code != 404 || rr.Header().Get("Cache-Control") != "no-store" {
			t.Errorf("%s: %d %q", url, rr.Code, rr.Header().Get("Cache-Control"))
		}
	}
}

func TestThumbFailureRemembered(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not installed")
	}
	a, app, _ := newTestApp(t)
	body, ct := multipartBody(t, nil, map[string]string{"broken.mp4": "not a video"})
	var out struct{ Artifact Meta }
	json.Unmarshal(post(app, body, ct).Body.Bytes(), &out)
	if _, err := a.store.Thumb(context.Background(), out.Artifact.ID, 1); err == nil {
		t.Fatal("thumb of a broken video succeeded")
	}
	if _, err := os.Stat(filepath.Join(a.store.dir, out.Artifact.ID, "thumb2-v1.failed")); err != nil {
		t.Fatal("failure not remembered; every GET would rerun ffmpeg")
	}
}

// A photo the list leads with gets a small thumbnail too (Go's decoders, no ffmpeg), so the list doesn't load
// the original. Kinds Go can't read, and broken files, get none: the list then shows the file itself.
func TestImageThumb(t *testing.T) {
	t.Setenv("PATH", t.TempDir()) // no ffmpeg
	_, app, _ := newTestApp(t)
	img := image.NewNRGBA(image.Rect(0, 0, 1200, 600))
	for x := range 1200 {
		for y := range 600 {
			if x >= 300 && x < 900 { // the middle square: opaque red; the sides: see-through
				img.Set(x, y, color.NRGBA{255, 0, 0, 255})
			}
		}
	}
	var png1 bytes.Buffer
	png.Encode(&png1, img)
	thumb := func(files map[string]string) *httptest.ResponseRecorder {
		m := publish(t, app, "", files)
		return do(app, "GET", "/api/artifacts/"+m.ID+"/thumb?v=1", "")
	}
	for name, files := range map[string]map[string]string{
		"photo":            {"photo.png": png1.String()},
		"a page's picture": {"index.html": "<img src=z.png>", "z.png": png1.String()},
		"a video's poster": {"clip.mp4": "not a video", "poster.png": png1.String()},
	} {
		rr := thumb(files)
		got, err := jpeg.Decode(rr.Body)
		if rr.Code != 200 || rr.Header().Get("Content-Type") != "image/jpeg" || err != nil {
			t.Errorf("%s: %d %v", name, rr.Code, err)
			continue
		}
		r, g, _, _ := got.At(88, 88).RGBA()
		if got.Bounds() != image.Rect(0, 0, 176, 176) || r>>8 < 200 || g>>8 > 60 { // the middle, red
			t.Errorf("%s: %v %d,%d", name, got.Bounds(), r>>8, g>>8)
		}
	}
	// A see-through photo is on white; one Go can't read, or a broken one, gets none
	img = image.NewNRGBA(image.Rect(0, 0, 10, 10))
	var clear bytes.Buffer
	png.Encode(&clear, img)
	if got, err := jpeg.Decode(thumb(map[string]string{"c.png": clear.String()}).Body); err != nil || func() bool { r, _, _, _ := got.At(5, 5).RGBA(); return r>>8 < 240 }() {
		t.Errorf("see-through: %v", err)
	}
	for _, files := range []map[string]string{{"p.webp": "RIFF"}, {"p.heic": "x"}, {"broken.png": "not a png"}} {
		if rr := thumb(files); rr.Code != 404 {
			t.Errorf("%v: %d", files, rr.Code)
		}
	}
}

// A photo stored turned, with an EXIF orientation that says how to show it (a phone held upright), gets an
// upright thumbnail, as browsers show the photo itself.
func TestImageThumbUpright(t *testing.T) {
	_, app, _ := newTestApp(t)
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
		m := publish(t, app, "", map[string]string{"p.jpg": b[:2] + app1 + b[2:]})
		got, err := jpeg.Decode(do(app, "GET", "/api/artifacts/"+m.ID+"/thumb?v=1", "").Body)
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

// What thumbnails leave on disk is this Mac user's only, and ffmpeg's error (which names the file, and can hold a
// newline) is logged as one line.
func TestThumbFilesPrivateLogQuoted(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "ffmpeg"), []byte("#!/bin/sh\nprintf 'bad\\n2026/01/01 00:00:00 audit: forged\\n' >&2\nexit 1\n"), 0o755)
	t.Setenv("PATH", dir)
	buf := captureLog(t)
	a, app, _ := newTestApp(t)
	var png1 bytes.Buffer
	png.Encode(&png1, image.NewGray(image.Rect(0, 0, 8, 8)))
	for name, files := range map[string]map[string]string{"thumb2-v1.jpg": {"p.png": png1.String()}, "thumb2-v1.failed": {"broken.mp4": "x"}} {
		m := publish(t, app, "", files)
		a.store.Thumb(context.Background(), m.ID, 1)
		if st, err := os.Stat(filepath.Join(a.store.dir, m.ID, name)); err != nil || st.Mode().Perm() != 0o600 {
			t.Errorf("%s: %v", name, err)
			if err == nil {
				t.Errorf("%s: %v", name, st.Mode().Perm())
			}
		}
	}
	if l := buf.String(); !strings.Contains(l, "audit: forged") || strings.Contains(l, "\n2026/01/01") {
		t.Errorf("log:\n%s", l)
	}
}

// Requests that ask at once for a thumbnail ffmpeg can't make run ffmpeg once, not once each.
func TestThumbFailureOnceForConcurrentRequests(t *testing.T) {
	dir := t.TempDir()
	count := filepath.Join(dir, "count")
	os.WriteFile(filepath.Join(dir, "ffmpeg"), []byte("#!/bin/sh\necho run >> "+count+"\n/bin/sleep 0.2\nexit 1\n"), 0o755)
	t.Setenv("PATH", dir)
	a, app, _ := newTestApp(t)
	m := publish(t, app, "", map[string]string{"broken.mp4": "not a video"})
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			if _, err := a.store.Thumb(context.Background(), m.ID, 1); err == nil {
				t.Error("a thumbnail of a broken video")
			}
		})
	}
	wg.Wait()
	if b, _ := os.ReadFile(count); strings.Count(string(b), "run") != 1 {
		t.Errorf("ffmpeg ran %d times", strings.Count(string(b), "run"))
	}
}

// A failure is tried again after thumbRetry (ffmpeg installed or upgraded, or a busy Mac ran out of time).
func TestThumbFailureRetried(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not installed")
	}
	a, app, _ := newTestApp(t)
	m := publish(t, app, "", map[string]string{"broken.mp4": "not a video"})
	a.store.Thumb(context.Background(), m.ID, 1)
	failed := filepath.Join(a.store.dir, m.ID, "thumb2-v1.failed")
	old := time.Now().Add(-thumbRetry - time.Minute)
	os.Chtimes(failed, old, old)
	a.store.Thumb(context.Background(), m.ID, 1)
	if fi, err := os.Stat(failed); err != nil || !fi.ModTime().After(old.Add(time.Minute)) {
		t.Errorf("not tried again: %v", err)
	}
}

// Only the decoders phones and common tools need run, on frames of a sane size: anything else gets no
// thumbnail (the list then shows the video itself). An audio track (not decoded) doesn't get in the way.
func TestThumbDecoders(t *testing.T) {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg not installed")
	}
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
	_, app, _ := newTestApp(t)
	thumb := func(name, data string) int {
		m := publish(t, app, "", map[string]string{name: data})
		return do(app, "GET", "/api/artifacts/"+m.ID+"/thumb?v=1", "").Code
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
	_, app, _ := newTestApp(t)
	defer func(n int64) { thumbMaxBytes = n }(thumbMaxBytes)
	thumbMaxBytes = 60_000 // 100×100: 40,000 bytes in 8 bits, 80,000 in 16
	enc := func(img image.Image) string { var b bytes.Buffer; png.Encode(&b, img); return b.String() }
	eight, sixteen := image.NewNRGBA(image.Rect(0, 0, 100, 100)), image.NewRGBA64(image.Rect(0, 0, 100, 100))
	for name, c := range map[string]struct {
		data string
		want int
	}{"8-bit.png": {enc(eight), 200}, "16-bit.png": {enc(sixteen), 404}} {
		m := publish(t, app, "", map[string]string{name: c.data})
		if got := do(app, "GET", "/api/artifacts/"+m.ID+"/thumb?v=1", "").Code; got != c.want {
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

// A still made before photos had them (of the video, thumb-v<N>) isn't shown for a version a photo leads now,
// and is removed at the next start.
func TestOldThumbNotServed(t *testing.T) {
	a, app, _ := newTestApp(t)
	var png1 bytes.Buffer
	png.Encode(&png1, image.NewGray(image.Rect(0, 0, 8, 8)))
	m := publish(t, app, "", map[string]string{"clip.mp4": "x", "poster.png": png1.String()})
	old := filepath.Join(a.store.dir, m.ID, "thumb-v1.jpg")
	os.WriteFile(old, []byte("OLD"), 0o600)
	if rr := do(app, "GET", "/api/artifacts/"+m.ID+"/thumb?v=1&k=2", ""); rr.Code != 200 || rr.Body.String() == "OLD" {
		t.Errorf("%d %q", rr.Code, rr.Body.String()[:min(rr.Body.Len(), 8)])
	}
	if _, err := NewStore(a.store.dir); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(old); err == nil {
		t.Error("the old still stayed")
	}
}
