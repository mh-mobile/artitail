package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"
	"time"
)

var thumbSem = make(chan struct{}, 1)

// A video ffmpeg couldn't do is tried again after this (ffmpeg installed or upgraded, or it ran out of time on a busy Mac).
const thumbRetry = 24 * time.Hour

// Thumb returns the path of a 176px square JPEG for version v's video entry,
// generating it with ffmpeg on first use. Versions never change after publish,
// so the file is valid forever. errNotFound if v is missing, the entry isn't a
// video, or ffmpeg is unavailable.
func (s *Store) Thumb(ctx context.Context, id string, v int) (string, error) {
	m, err := s.get(id)
	if err != nil {
		return "", err
	}
	ver, ok := m.At(v)
	if v < 1 || !ok {
		return "", errNotFound
	}
	// Pin the demuxer to the container the extension claims, so a playlist
	// disguised as .mp4 can't make ffmpeg read other files or URLs.
	demux := map[string]string{".mp4": "mov", ".mov": "mov", ".m4v": "mov", ".webm": "matroska"}[strings.ToLower(path.Ext(ver.Entry))]
	if demux == "" {
		return "", errNotFound
	}
	out := filepath.Join(s.dir, id, fmt.Sprintf("thumb-v%d.jpg", v))
	if _, err := os.Stat(out); err == nil {
		return out, nil
	}
	failed := strings.TrimSuffix(out, ".jpg") + ".failed"
	if fi, err := os.Stat(failed); err == nil && time.Since(fi.ModTime()) < thumbRetry { // not ffmpeg on every GET for a video it can't do
		return "", errNotFound
	}
	select { // GETs can trigger this (even from artifact pages), so run one ffmpeg at a time
	case thumbSem <- struct{}{}:
		defer func() { <-thumbSem }()
	case <-ctx.Done(): // client gave up; don't queue behind other jobs
		return "", ctx.Err()
	}
	if _, err := os.Stat(out); err == nil { // made while we waited
		return out, nil
	}
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		return "", errNotFound
	}
	// In .tmp, not the artifact dir, so a concurrent Delete's RemoveAll can't trip over it.
	tmp, err := os.CreateTemp(filepath.Join(s.dir, ".tmp"), "thumb-*.jpg") // .jpg: ffmpeg picks the output format by extension
	if err != nil {
		return "", err
	}
	tmp.Close()
	defer os.Remove(tmp.Name())
	run, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	in := filepath.Join(s.dir, id, fmt.Sprintf("v%d", v), filepath.FromSlash(ver.Entry))
	cmd := exec.CommandContext(run, ffmpeg, "-nostdin", "-loglevel", "error", "-protocol_whitelist", "file",
		"-ss", "0.1", "-f", demux, "-i", in, "-frames:v", "1",
		"-vf", "scale=176:176:force_original_aspect_ratio=increase,crop=176:176", "-q:v", "4", "-y", tmp.Name())
	if b, err := cmd.CombinedOutput(); err != nil {
		log.Printf("thumb %s v%d: %v: %s", id, v, err, b)
		if ctx.Err() == nil { // the video's fault (bad file or 20s timeout), not a client that went away
			s.inArtifact(id, v, func() { os.WriteFile(failed, nil, 0o644) })
		}
		return "", errNotFound
	}
	var rerr error = errNotFound
	s.inArtifact(id, v, func() { rerr = os.Rename(tmp.Name(), out) })
	return out, rerr
}
