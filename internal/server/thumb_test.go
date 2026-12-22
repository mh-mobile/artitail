package server

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"artitail/internal/store"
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
		var out struct{ Artifact store.Meta }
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
	st1, _ := os.Stat(filepath.Join(a.Store.Dir(), id, "thumb3-v1.jpg"))
	get("/api/artifacts/" + id + "/thumb?v=1")
	st2, _ := os.Stat(filepath.Join(a.Store.Dir(), id, "thumb3-v1.jpg"))
	if st1 == nil || !st1.ModTime().Equal(st2.ModTime()) {
		t.Fatal("thumb regenerated instead of reused")
	}
	for _, url := range []string{"/api/artifacts/" + id + "/thumb", "/api/artifacts/" + id + "/thumb?v=2", "/api/artifacts/" + publish("notes.txt", "x") + "/thumb?v=1"} {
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
	var out struct{ Artifact store.Meta }
	json.Unmarshal(post(app, body, ct).Body.Bytes(), &out)
	if _, err := a.Store.Thumb(context.Background(), out.Artifact.ID, 1); err == nil {
		t.Fatal("thumb of a broken video succeeded")
	}
	if _, err := os.Stat(filepath.Join(a.Store.Dir(), out.Artifact.ID, "thumb3-v1.failed")); err != nil {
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
	for name, files := range map[string]map[string]string{"thumb3-v1.jpg": {"p.png": png1.String()}, "thumb3-v1.failed": {"broken.mp4": "x"}} {
		m := publish(t, app, "", files)
		a.Store.Thumb(context.Background(), m.ID, 1)
		if st, err := os.Stat(filepath.Join(a.Store.Dir(), m.ID, name)); err != nil || st.Mode().Perm() != 0o600 {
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
			if _, err := a.Store.Thumb(context.Background(), m.ID, 1); err == nil {
				t.Error("a thumbnail of a broken video")
			}
		})
	}
	wg.Wait()
	if b, _ := os.ReadFile(count); strings.Count(string(b), "run") != 1 {
		t.Errorf("ffmpeg ran %d times", strings.Count(string(b), "run"))
	}
}

// A still of a kind no longer used isn't shown, and is removed at the next start: thumb-v<N> (of the video,
// made before photos had them) and thumb2-v<N> (of image-2, before the first photo by order led).
func TestOldThumbNotServed(t *testing.T) {
	for _, name := range []string{"thumb-v1.jpg", "thumb2-v1.jpg"} {
		a, app, _ := newTestApp(t)
		var png1 bytes.Buffer
		png.Encode(&png1, image.NewGray(image.Rect(0, 0, 8, 8)))
		m := publish(t, app, "", map[string]string{"clip.mp4": "x", "poster.png": png1.String()})
		old := filepath.Join(a.Store.Dir(), m.ID, name)
		os.WriteFile(old, []byte("OLD"), 0o600)
		if rr := do(app, "GET", "/api/artifacts/"+m.ID+"/thumb?v=1&k=3", ""); rr.Code != 200 || rr.Body.String() == "OLD" {
			t.Errorf("%s: %d %q", name, rr.Code, rr.Body.String()[:min(rr.Body.Len(), 8)])
		}
		if _, err := store.NewStore(a.Store.Dir()); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(old); err == nil {
			t.Errorf("%s stayed", name)
		}
	}
}

// A board's row and thumbnail lead with the first picture it shows (in its nodes' order: a file, then a group's
// background), not its first image by path; one that shows none has none, whatever images are with it.
func TestBoardLead(t *testing.T) {
	a, app, _ := newTestApp(t)
	pic := func(c color.Color) string {
		img := image.NewRGBA(image.Rect(0, 0, 8, 8))
		for i := range 64 {
			img.Set(i%8, i/8, c)
		}
		var b bytes.Buffer
		png.Encode(&b, img)
		return b.String()
	}
	node := func(id, kind, more string) string {
		return `{"id":"` + id + `","type":"` + kind + `","x":0,"y":0,"width":10,"height":10,` + more + `}`
	}
	red, blue := color.RGBA{255, 0, 0, 255}, color.RGBA{0, 0, 255, 255}
	m := publish(t, app, "", map[string]string{"b.canvas": `{"nodes":[` + node("t", "text", `"text":"x"`) + "," + node("f", "file", `"file":"Z.png"`) + "," +
		node("g", "group", `"background":"y.png"`) + `]}`, "a.png": pic(blue), "y.png": pic(blue), "z.png": pic(red)})
	if img := listRowOf(a.Store, m).Image; m.Entry != "b.canvas" || img != "z.png" {
		t.Errorf("%s leads with %q", m.Entry, img)
	}
	p, err := a.Store.Thumb(context.Background(), m.ID, 1)
	f, _ := os.Open(p)
	if err != nil || f == nil {
		t.Fatalf("no thumbnail: %v", err)
	}
	defer f.Close()
	if img, err := jpeg.Decode(f); err != nil || filepath.Base(p) != "thumb3b-v1.jpg" {
		t.Errorf("%s: %v", p, err)
	} else if r, _, b, _ := img.At(88, 88).RGBA(); r>>8 < 200 || b>>8 > 60 {
		t.Errorf("not of the picture shown: %v", img.At(88, 88))
	}
	m = publish(t, app, "", map[string]string{"b.canvas": `{"nodes":[` + node("t", "text", `"text":"x"`) + `]}`, "a.png": pic(blue)})
	if _, err := a.Store.Thumb(context.Background(), m.ID, 1); listRowOf(a.Store, m).Image != "" || err == nil {
		t.Errorf("a board showing no picture: %q, %v", listRowOf(a.Store, m).Image, err)
	}
}
