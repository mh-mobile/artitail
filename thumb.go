package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	_ "image/gif"
	"image/jpeg"
	_ "image/png"
	"io"
	"log"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

// GETs can trigger ffmpeg or decoding a photo (even from artifact pages), and so can questions: one at a time
var thumbSem = make(chan struct{}, 1)

// A thumbnail that couldn't be made is tried again after this (ffmpeg installed or upgraded, or it ran out of time on a busy Mac).
const thumbRetry = 24 * time.Hour

// videoDemux is ffmpeg's demuxer for a video file by its extension; "" if it isn't one.
func videoDemux(name string) string {
	return map[string]string{".mp4": "mov", ".mov": "mov", ".m4v": "mov", ".webm": "matroska"}[strings.ToLower(path.Ext(name))]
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
	demux := videoDemux(ver.Entry)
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

// Thumb returns the path of a 176px square JPEG of what the list shows for version v (ui/app.js lead): its
// first image file, else its video entry. Made on first use (ffmpeg for a video); versions never change after
// publish, so the file is valid forever. errNotFound if v is missing, it has neither, the image is of a kind
// Go can't read (WebP, HEIC, SVG…: the list shows the file itself), or ffmpeg is unavailable.
func (s *Store) Thumb(ctx context.Context, id string, v int) (string, error) {
	m, err := s.get(id)
	if err != nil {
		return "", err
	}
	ver, ok := m.At(v)
	if v < 1 || !ok {
		return "", errNotFound
	}
	ext := func(f string) string { return strings.ToLower(path.Ext(f)) }
	pic := slices.IndexFunc(ver.Files, func(f string) bool { _, ok := thumbImage[ext(f)]; return ok })
	demux := videoDemux(ver.Entry)
	if pic >= 0 && !thumbImage[ext(ver.Files[pic])] || pic < 0 && demux == "" {
		return "", errNotFound
	}
	out := filepath.Join(s.dir, id, fmt.Sprintf("thumb-v%d.jpg", v))
	if _, err := os.Stat(out); err == nil {
		return out, nil
	}
	failed := strings.TrimSuffix(out, ".jpg") + ".failed"
	failedLately := func() bool { fi, err := os.Stat(failed); return err == nil && time.Since(fi.ModTime()) < thumbRetry }
	if failedLately() { // not ffmpeg on every GET for a video it can't do
		return "", errNotFound
	}
	select {
	case thumbSem <- struct{}{}:
		defer func() { <-thumbSem }()
	case <-ctx.Done(): // client gave up; don't queue behind other jobs
		return "", ctx.Err()
	}
	// Made, or failed, while we waited (the list asks for a thumbnail from several requests at once)
	if _, err := os.Stat(out); err == nil {
		return out, nil
	}
	if failedLately() {
		return "", errNotFound
	}
	dir := filepath.Join(s.dir, id, fmt.Sprintf("v%d", v))
	var b []byte
	if pic >= 0 {
		b, err = imageThumb(filepath.Join(dir, filepath.FromSlash(ver.Files[pic])))
	} else {
		b, err = videoFrame(ctx, filepath.Join(dir, filepath.FromSlash(ver.Entry)), demux, 0.1, "scale=176:176:force_original_aspect_ratio=increase,crop=176:176")
	}
	if errors.Is(err, exec.ErrNotFound) {
		return "", errNotFound
	}
	if err != nil {
		log.Printf("thumb %s v%d: %q", id, v, err) // quoted: it can carry file names
		// The file's fault (bad file, no frame or 20s timeout), not a client that went away
		if ctx.Err() == nil {
			s.inArtifact(id, v, func() { os.WriteFile(failed, nil, 0o600) })
		}
		return "", errNotFound
	}
	// Written in .tmp, not the artifact dir, so a concurrent Delete can't trip over it.
	tmp, err := os.CreateTemp(filepath.Join(s.dir, ".tmp"), "thumb-*.jpg")
	if err != nil {
		return "", err
	}
	defer os.Remove(tmp.Name())
	_, werr := tmp.Write(b)
	if err := errors.Join(werr, tmp.Close()); err != nil {
		return "", err
	}
	var rerr error = errNotFound
	s.inArtifact(id, v, func() { rerr = os.Rename(tmp.Name(), out) })
	return out, rerr
}

// The image files the list may lead with (kind() in ui/app.js): true for those Go reads for a thumbnail
var thumbImage = map[string]bool{".png": true, ".jpg": true, ".jpeg": true, ".gif": true,
	".webp": false, ".svg": false, ".heic": false, ".heif": false, ".avif": false}

// imageThumb makes a 176px square JPEG of the image file in: its middle, each pixel the average of those it
// covers, on white (a JPEG has no transparency). Go's own decoders: no ffmpeg or ImageIO for uploaded photos.
func imageThumb(in string) ([]byte, error) {
	f, err := os.Open(in)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	cfg, _, err := image.DecodeConfig(f)
	if err != nil {
		return nil, err
	}
	if cfg.Width*cfg.Height > videoMaxPixels {
		return nil, fmt.Errorf("%dx%d is too big", cfg.Width, cfg.Height)
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}
	src, _, err := image.Decode(f)
	if err != nil {
		return nil, err
	}
	const n = 176
	r := src.Bounds()
	side := min(r.Dx(), r.Dy())
	x0, y0 := r.Min.X+(r.Dx()-side)/2, r.Min.Y+(r.Dy()-side)/2
	dst := image.NewRGBA(image.Rect(0, 0, n, n))
	for y := range n {
		for x := range n {
			// The source pixels this one covers (at least one: a small image is enlarged)
			sx0, sy0 := x0+x*side/n, y0+y*side/n
			sx1, sy1 := max(x0+(x+1)*side/n, sx0+1), max(y0+(y+1)*side/n, sy0+1)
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
