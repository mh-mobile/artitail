package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

// Meta is one artifact. Files live in <data>/<id>/v<Version>/.
// Entry/Files/Version describe the latest version; Versions lists all of them.
type Meta struct {
	ID          string        `json:"id"`
	Title       string        `json:"title"`
	Description string        `json:"description,omitempty"`
	Tags        []string      `json:"tags,omitempty"`
	Project     string        `json:"project,omitempty"` // where it belongs (a repository name); "": none
	Entry       string        `json:"entry"`
	Version     int           `json:"version"`
	Files       []string      `json:"files"`
	Created     time.Time     `json:"created"`
	Updated     time.Time     `json:"updated"`
	Versions    []VersionInfo `json:"versions"`
	CreatedBy   string        `json:"created_by,omitempty"` // of the latest version; set by the server, never by clients
	// Highest version number ever used, once the latest was deleted. Numbers are never reused:
	// files are served as immutable, so a reused v3 URL would show the deleted v3 from caches.
	LastVersion int `json:"last_version,omitempty"`
}

type VersionInfo struct {
	Version   int       `json:"version"`
	Entry     string    `json:"entry"`
	Files     []string  `json:"files"`
	Created   time.Time `json:"created"`
	CreatedBy string    `json:"created_by,omitempty"` // tailnet device that published it
}

// At returns version n (0 = latest).
func (m *Meta) At(n int) (VersionInfo, bool) {
	if n <= 0 {
		n = m.Version
	}
	for _, v := range m.Versions {
		if v.Version == n {
			return v, true
		}
	}
	return VersionInfo{}, false
}

// ponytail: meta.json per artifact + directory scan, no DB. Fine for thousands; add SQLite when listing gets slow.
type Store struct {
	dir string
	mu  sync.Mutex
	// deleted hears of every version about to be deleted (v 0: the whole artifact), so share links to it die
	// with it and can't come back if the same id is imported later. If it fails, nothing is deleted (a link
	// only dropped in memory would come back after a restart). nil: nothing to tell.
	deleted func(id string, v int) error
}

var errNotFound = errors.New("not found")

func NewStore(dir string) (*Store, error) {
	dir = filepath.Clean(dir)                // error paths are clean; redacting them (import) compares against this
	os.RemoveAll(filepath.Join(dir, ".tmp")) // leftovers from a crash mid-upload or mid-thumbnail
	if err := os.MkdirAll(filepath.Join(dir, ".tmp"), 0o755); err != nil {
		return nil, err
	}
	return &Store{dir: dir}, nil
}

func validID(id string) bool {
	if len(id) != 12 {
		return false
	}
	_, err := hex.DecodeString(id)
	// Lowercase only: on a case-insensitive disk "ABC…" would alias "abc…" under a second name.
	return err == nil && id == strings.ToLower(id)
}

// cleanPath validates an artifact-relative file path (slash separated).
func cleanPath(p string) (string, error) {
	p = path.Clean(strings.TrimPrefix(strings.ReplaceAll(p, "\\", "/"), "./"))
	if p == "." || !filepath.IsLocal(filepath.FromSlash(p)) || strings.HasPrefix(p, ".") || strings.Contains(p, "/.") {
		return "", fmt.Errorf("invalid file path %q", p)
	}
	return p, nil
}

// cleanProject checks a project name: trimmed, no control characters, at most 64 characters. "" is none.
func cleanProject(p string) (string, error) {
	p = strings.TrimSpace(p)
	if utf8.RuneCountInString(p) > 64 || strings.ContainsFunc(p, unicode.IsControl) {
		return "", fmt.Errorf("invalid project name %q (at most 64 characters, no control characters)", p)
	}
	return p, nil
}

// projectSpelling returns p as an existing project spells it, ignoring case, so "ArtiTail" joins "artitail"
// (there is no rename screen to merge them later). Not as self spells it: then its own case can change.
// Reads metas without the lock, as List does.
func (s *Store) projectSpelling(p, self string) string {
	if p == "" {
		return ""
	}
	ents, _ := os.ReadDir(s.dir)
	for _, e := range ents {
		if m, err := s.get(e.Name()); err == nil && m.ID != self && m.Project != p && strings.EqualFold(m.Project, p) {
			return m.Project
		}
	}
	return p
}

// Limits of a meta, the same for publishing, editing and importing a backup: what's published can be restored.
const (
	metaMaxText = 64 << 10 // title, description and tags together: List sends them all each time
	metaMax     = 8 << 20  // meta.json, which grows with versions × files (List reads every one)
)

func checkMeta(m *Meta) error {
	if len(m.Title)+len(m.Description)+len(strings.Join(m.Tags, "")) > metaMaxText {
		return fmt.Errorf("title, description and tags are too long (%d KB together at most)", metaMaxText>>10)
	}
	if b, _ := json.Marshal(m); len(b) > metaMax {
		return errors.New("too many versions and files: delete old versions first")
	}
	return nil
}

// cleanTags trims tags and drops empty and repeated ones.
func cleanTags(tags []string) []string {
	var out []string
	for _, t := range tags {
		if t = strings.TrimSpace(t); t != "" && !slices.Contains(out, t) {
			out = append(out, t)
		}
	}
	return out
}

// foldName is a file name as the disk tells names apart: macOS ignores case and Unicode normal form
// (café typed two ways is one file).
func foldName(p string) string { return strings.ToLower(norm.NFC.String(p)) }

// pathless keeps this Mac's paths (the data folder is in the home folder, named after the user) out of an
// error that goes back to the client; the whole error is logged.
func pathless(err error) error {
	if pe := (*fs.PathError)(nil); errors.As(err, &pe) {
		log.Printf("store: %v", err)
		return fmt.Errorf("%s failed: %w", pe.Op, pe.Err)
	}
	return err
}

// Publish creates a new artifact (in.ID == "") or a new version of in.ID.
// add is called with put to stream files in; in is read after add returns so
// callers may fill metadata while parsing (multipart field order is arbitrary).
func (s *Store) Publish(in *Meta, add func(put func(name string, r io.Reader) error) error) (*Meta, error) {
	tmp, err := os.MkdirTemp(filepath.Join(s.dir, ".tmp"), "up-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmp)

	var files []string
	seen := map[string]bool{}
	put := func(name string, r io.Reader) error {
		p, err := cleanPath(name)
		if err != nil {
			return err
		}
		if k := foldName(p); seen[k] {
			return fmt.Errorf("duplicate file name: %s", p)
		} else {
			seen[k] = true
		}
		dst := filepath.Join(tmp, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return err
		}
		f, err := os.Create(dst)
		if err != nil {
			return err
		}
		if _, err := io.Copy(f, r); err != nil {
			f.Close()
			return err
		}
		files = append(files, p)
		return f.Close()
	}
	if err := add(put); err != nil {
		return nil, pathless(err)
	}
	if len(files) == 0 {
		return nil, errors.New("no files")
	}
	sort.Strings(files)
	id := in.ID
	if id != "" && !validID(id) {
		return nil, errNotFound
	}
	// Only a new artifact takes a project: agents pass theirs on every publish, and a new version from
	// another repository must not move it (moving is an edit)
	var project string
	if id == "" {
		if project, err = cleanProject(in.Project); err != nil {
			return nil, err
		}
		project = s.projectSpelling(project, "")
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	now := time.Now().UTC()
	m := &Meta{Created: now}
	if id != "" {
		if m, err = s.get(id); err != nil {
			return nil, err
		}
	} else {
		b := make([]byte, 6)
		rand.Read(b)
		m.ID = hex.EncodeToString(b)
		m.Project = project
	}
	if t := strings.TrimSpace(in.Title); t != "" {
		m.Title = t
	}
	if m.Title == "" {
		m.Title = files[0]
	}
	if in.Description != "" {
		m.Description = in.Description
	}
	if in.Tags != nil {
		m.Tags = cleanTags(in.Tags)
	}
	m.Entry = pickEntry(in.Entry, files)
	if m.Entry == "" {
		return nil, fmt.Errorf("entry %q is not among uploaded files", in.Entry)
	}
	m.Version = max(m.Version, m.LastVersion) + 1
	m.Files = files
	m.Updated = now
	m.CreatedBy = in.CreatedBy
	m.Versions = append(m.Versions, VersionInfo{Version: m.Version, Entry: m.Entry, Files: files, Created: now, CreatedBy: in.CreatedBy})
	if err := checkMeta(m); err != nil {
		return nil, err
	}

	vdir := filepath.Join(s.dir, m.ID, fmt.Sprintf("v%d", m.Version))
	if err := os.MkdirAll(filepath.Dir(vdir), 0o755); err != nil {
		return nil, err
	}
	// A crash between this rename and the meta write leaves an orphan v<N> that meta doesn't know; clear it.
	if err := os.RemoveAll(vdir); err != nil {
		return nil, err
	}
	if err := os.Rename(tmp, vdir); err != nil {
		return nil, err
	}
	if err := writeJSONAtomic(filepath.Join(s.dir, m.ID, "meta.json"), m); err != nil {
		return nil, err
	}
	return m, nil
}

func pickEntry(want string, files []string) string {
	if want != "" {
		if p, err := cleanPath(want); err == nil {
			for _, f := range files {
				if f == p {
					return f
				}
			}
		}
		return ""
	}
	// Prefer what a viewer would open: index.html, then by kind, shallowest path first.
	rank := func(f string) int {
		if f == "index.html" {
			return 0
		}
		for i, exts := range []string{".html .htm", ".mp4 .mov .m4v .webm", ".pdf", ".md .markdown", ".png .jpg .jpeg .gif .webp .svg"} {
			if strings.Contains(exts+" ", strings.ToLower(path.Ext(f))+" ") && path.Ext(f) != "" {
				return 1 + i
			}
		}
		return 9
	}
	best := files[0]
	for _, f := range files[1:] {
		if r, b := rank(f), rank(best); r < b || r == b && strings.Count(f, "/") < strings.Count(best, "/") {
			best = f
		}
	}
	return best
}

func writeJSONAtomic(name string, v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	tmp := name + ".tmp"
	f, err := os.Create(tmp)
	if err != nil {
		return err
	}
	if _, err := f.Write(b); err != nil {
		f.Close()
		return err
	}
	if err := f.Sync(); err != nil { // a power loss must not leave a truncated meta.json (artifact would vanish)
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(tmp, name)
}

func (s *Store) get(id string) (*Meta, error) {
	if !validID(id) {
		return nil, errNotFound
	}
	b, err := os.ReadFile(filepath.Join(s.dir, id, "meta.json"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, errNotFound
	} else if err != nil {
		return nil, err
	}
	var m Meta
	if err := json.Unmarshal(b, &m); err != nil {
		return nil, err
	}
	if len(m.Versions) == 0 { // written before version history existed (all were v1)
		m.Versions = []VersionInfo{{Version: m.Version, Entry: m.Entry, Files: m.Files, Created: m.Updated}}
	}
	return &m, nil
}

// Delete removes an artifact and all its versions.
func (s *Store) Delete(id string) error {
	if _, err := s.get(id); err != nil { // also validates id, so RemoveAll can't escape the data dir
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.forget(id, 0); err != nil {
		return err
	}
	return os.RemoveAll(filepath.Join(s.dir, id))
}

// DeleteVersion removes one version. The previous one becomes the latest if it was the latest;
// the others keep their numbers. The only version can't go (delete the artifact).
func (s *Store) DeleteVersion(id string, v int) (*Meta, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	m, err := s.get(id)
	if err != nil {
		return nil, err
	}
	i := slices.IndexFunc(m.Versions, func(x VersionInfo) bool { return x.Version == v })
	if i < 0 {
		return nil, errNotFound
	}
	if len(m.Versions) == 1 {
		return nil, errors.New("it is the only version: delete the artifact instead")
	}
	if err := s.forget(id, v); err != nil {
		return nil, err
	}
	m.LastVersion = max(m.LastVersion, m.Version)
	m.Versions = slices.Delete(m.Versions, i, i+1)
	if v == m.Version {
		l := m.Versions[len(m.Versions)-1]
		m.Version, m.Entry, m.Files, m.CreatedBy = l.Version, l.Entry, l.Files, l.CreatedBy
	}
	// Meta first: a crash after it leaves only an unlisted directory, never a listed version without files.
	if err := writeJSONAtomic(filepath.Join(s.dir, id, "meta.json"), m); err != nil {
		return nil, err
	}
	dir := filepath.Join(s.dir, id)
	for _, f := range []string{fmt.Sprintf("thumb-v%d.jpg", v), fmt.Sprintf("thumb-v%d.failed", v)} {
		os.Remove(filepath.Join(dir, f))
	}
	return m, os.RemoveAll(filepath.Join(dir, fmt.Sprintf("v%d", v)))
}

func (s *Store) forget(id string, v int) error {
	if s.deleted == nil {
		return nil
	}
	if err := s.deleted(id, v); err != nil {
		log.Printf("delete %s v%d: share links: %v", id, v, err)
		return errors.New("共有リンクを消せなかったので、削除をやめました")
	}
	return nil
}

// Edit changes an artifact's title, description and tags; nil keeps one. Files and versions stay, and so does
// Updated (the list's order is by new versions, not by edits).
func (s *Store) Edit(id string, title, description *string, tags *[]string, project *string) (*Meta, error) {
	var p string
	if project != nil {
		var err error
		if p, err = cleanProject(*project); err != nil {
			return nil, err
		}
		p = s.projectSpelling(p, id)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	m, err := s.get(id)
	if err != nil {
		return nil, err
	}
	if title != nil {
		if m.Title = strings.TrimSpace(*title); m.Title == "" {
			return nil, errors.New("title can't be empty")
		}
	}
	if description != nil {
		m.Description = strings.TrimSpace(*description)
	}
	if project != nil {
		m.Project = p
	}
	if tags != nil {
		m.Tags = cleanTags(*tags)
	}
	if err := checkMeta(m); err != nil {
		return nil, err
	}
	return m, writeJSONAtomic(filepath.Join(s.dir, id, "meta.json"), m)
}

// inArtifact runs f under the store lock if the artifact still exists, so
// writes into its directory can't race Delete's RemoveAll.
func (s *Store) inArtifact(id string, f func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := os.Stat(filepath.Join(s.dir, id, "meta.json")); err == nil {
		f()
	}
}

func (s *Store) Get(id string) (*Meta, error) { return s.get(id) }

// List returns artifacts newest first, filtered by a substring query and/or tag.
func (s *Store) List(q, tag, project string) ([]*Meta, error) {
	ents, err := os.ReadDir(s.dir)
	if err != nil {
		return nil, err
	}
	q = strings.ToLower(q)
	out := []*Meta{}
	for _, e := range ents {
		m, err := s.get(e.Name())
		if err != nil {
			continue
		}
		if tag != "" && !slices.Contains(m.Tags, tag) || project != "" && !strings.EqualFold(m.Project, project) {
			continue
		}
		if q != "" && !strings.Contains(strings.ToLower(m.Title+"\n"+m.Description+"\n"+strings.Join(m.Tags, " ")+"\n"+m.Entry+"\n"+m.Project), q) {
			continue
		}
		out = append(out, m)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Updated.After(out[j].Updated) })
	return out, nil
}

// Open opens a file of a version; version 0 means latest.
func (s *Store) Open(id string, version int, name string) (*os.File, error) {
	m, err := s.get(id)
	if err != nil {
		return nil, err
	}
	if version <= 0 {
		version = m.Version
	}
	p, err := cleanPath(name)
	if _, ok := m.At(version); err != nil || !ok {
		return nil, errNotFound
	}
	f, err := os.Open(filepath.Join(s.dir, id, fmt.Sprintf("v%d", version), filepath.FromSlash(p)))
	if err != nil {
		return nil, errNotFound
	}
	if st, err := f.Stat(); err != nil || st.IsDir() {
		f.Close()
		return nil, errNotFound
	}
	return f, nil
}

// Thumb returns the path of a 176px square JPEG for version v's video entry,
// generating it with ffmpeg on first use. Versions never change after publish,
// so the file is valid forever. errNotFound if v is missing, the entry isn't a
// video, or ffmpeg is unavailable.
var thumbSem = make(chan struct{}, 1)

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
	if _, err := os.Stat(failed); err == nil { // don't rerun ffmpeg on every GET for a video it can't decode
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
			s.inArtifact(id, func() { os.WriteFile(failed, nil, 0o644) })
		}
		return "", errNotFound
	}
	var rerr error = errNotFound
	s.inArtifact(id, func() { rerr = os.Rename(tmp.Name(), out) })
	return out, rerr
}
