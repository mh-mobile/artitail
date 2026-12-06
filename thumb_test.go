package main

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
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
	st1, _ := os.Stat(filepath.Join(a.store.dir, id, "thumb-v1.jpg"))
	get("/api/artifacts/" + id + "/thumb?v=1")
	st2, _ := os.Stat(filepath.Join(a.store.dir, id, "thumb-v1.jpg"))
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
	if _, err := os.Stat(filepath.Join(a.store.dir, out.Artifact.ID, "thumb-v1.failed")); err != nil {
		t.Fatal("failure not remembered; every GET would rerun ffmpeg")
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
	failed := filepath.Join(a.store.dir, m.ID, "thumb-v1.failed")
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
