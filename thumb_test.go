package main

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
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
