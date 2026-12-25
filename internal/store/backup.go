package store

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"
)

// A backup is a zip of <id>/meta.json, <id>/v<N>/<file> and <id>/comments/<picture> for every artifact. Only what meta lists goes in:
// no thumbnails (made again), no tsnet state (node keys live elsewhere), no leftovers.

// Limits for reading a backup, so a crafted zip can't fill the disk or memory. Not on the whole backup's
// size (a library of videos grows past any): each artifact must leave DiskSpare free.
const importMaxVersion = 1 << 20 // far above any real count; keeps version arithmetic from overflowing

var (
	importMaxEntries       = 1_000_000
	importMaxDir     int64 = 256 << 20 // bytes of a zip's list of files: a real one of a million is ~150 MB
)

// zipCounter stops archive/zip's parse of a zip's central directory once it has read more headers than
// importMaxEntries, or more than importMaxDir bytes. archive/zip reads headers until a bad one, whatever count
// the zip declares, and keeps each one's name, extra field and comment (up to 64 KB each), so len(z.File)
// can be checked only after the whole directory is in memory (~4x the zip, for a zip of empty entries).
// It counts header signatures in what is read: one split between two reads is missed (it reads 4 KB at a
// time, so ~1% more at most), and len(z.File) is checked after.
type zipCounter struct {
	io.ReaderAt
	headers int
	read    int64
	parsed  bool // what's read now is files
}

var (
	ErrTooManyFiles = fmt.Errorf("%w: too many files", ErrBadBackup)
	errDirTooLarge  = fmt.Errorf("%w: its list of files is too large", ErrBadBackup)
)

func (c *zipCounter) ReadAt(p []byte, off int64) (int, error) {
	n, err := c.ReaderAt.ReadAt(p, off)
	if !c.parsed {
		if c.headers += bytes.Count(p[:n], []byte("PK\x01\x02")); c.headers > importMaxEntries {
			return 0, ErrTooManyFiles
		}
		if c.read += int64(n); c.read > importMaxDir {
			return 0, errDirTooLarge
		}
	}
	return n, err
}

// zipDeclared is how many files the end of a zip says it holds, found as archive/zip finds it: it sizes a slice
// by that count (up to the zip's size / 30) before it reads any of the directory, which zipCounter then counts.
// 0 when there's no end record (archive/zip refuses the zip).
func zipDeclared(r io.ReaderAt, size int64) uint64 {
	le := binary.LittleEndian
	n := min(size, 65*1024)
	b := make([]byte, n)
	if _, err := r.ReadAt(b, size-n); err != nil && err != io.EOF {
		return 0
	}
	// The last end record, and only if its comment fits (archive/zip looks in the last 1 KB first: the same one)
	i := len(b) - 22
	for i >= 0 && string(b[i:i+4]) != "PK\x05\x06" {
		i--
	}
	if i < 0 || i+22+int(le.Uint16(b[i+20:])) > len(b) {
		return 0
	}
	count := uint64(le.Uint16(b[i+10:]))
	if count != 0xffff && le.Uint32(b[i+12:]) != 0xffffffff && le.Uint32(b[i+16:]) != 0xffffffff {
		return count
	}
	// zip64: a locator just before the end record says where the zip64 one is, which has the count
	end := size - n + int64(i)
	loc := make([]byte, 20)
	if end < 20 {
		return count
	}
	if _, err := r.ReadAt(loc, end-20); err != nil {
		return 0
	}
	if string(loc[:4]) != "PK\x06\x07" || le.Uint32(loc[4:]) != 0 || le.Uint32(loc[16:]) != 1 {
		return count
	}
	off := int64(le.Uint64(loc[8:]))
	if off < 0 {
		return count
	}
	end64 := make([]byte, 56)
	if _, err := r.ReadAt(end64, off); err != nil || string(end64[:4]) != "PK\x06\x06" {
		return 0
	}
	return le.Uint64(end64[32:])
}

// Export writes every artifact to w as a zip and returns how many went in. It takes no lock (a slow reader
// must not hold up publishing): the store writes meta and versions with renames, so each read sees whole
// files. A version whose files vanish meanwhile is left out if it was deleted (its meta no longer lists it);
// the meta in the zip lists only what was copied.
// Anything else that can't be read is logged and the zip finished without it, but the error is ErrLeftOut:
// a backup that lacks something without saying so is found out only when it's needed.
func (s *Store) Export(w io.Writer) (int, error) {
	ents, err := os.ReadDir(s.dir)
	if err != nil {
		return 0, err
	}
	z := zip.NewWriter(w)
	n := 0
	var left ErrLeftOut
	for _, e := range ents {
		if !validID(e.Name()) {
			continue // .tmp
		}
		m, err := s.get(e.Name())
		if errors.Is(err, ErrNotFound) {
			// Deleted meanwhile, or an empty folder left by a crash: nothing to back up. A folder of files without
			// meta is something that can't be read.
			ents, derr := os.ReadDir(filepath.Join(s.dir, e.Name()))
			if len(ents) == 0 && (derr == nil || errors.Is(derr, fs.ErrNotExist)) {
				continue
			}
			err = errors.New("its folder has no meta.json")
		}
		if err != nil {
			log.Printf("export: %s left out: %q", e.Name(), err)
			left = append(left, e.Name())
			continue
		}
		var kept []VersionInfo
		for _, v := range m.Versions {
			missing, err := s.exportVersion(z, m.ID, v)
			if err != nil {
				return n, err // the zip itself failed (the writer): it can't be finished
			}
			if missing == nil {
				kept = append(kept, v)
			} else if !errors.Is(missing, fs.ErrNotExist) || !s.deletedNow(m.ID, v.Version) {
				log.Printf("export: %s v%d left out: %q", m.ID, v.Version, missing)
				left = append(left, fmt.Sprintf("%s v%d", m.ID, v.Version))
			}
		}
		if len(kept) == 0 {
			log.Printf("export: %s left out: its files are gone", m.ID)
			continue
		}
		m.Versions = kept
		reconcileDone(m)
		comments, lost, err := s.exportCommentImages(z, m)
		if err != nil {
			return n, err
		}
		m.Comments = comments
		left = append(left, lost...)
		// After its files, so it lists only versions that are in the zip. Compact: what checkMeta measures.
		b, _ := json.Marshal(m)
		if err := add(z, m.ID+"/meta.json", m.Updated, func(w io.Writer) error { _, err := w.Write(b); return err }); err != nil {
			return n, err
		}
		n++
	}
	if err := z.Close(); err != nil {
		return n, err
	}
	if left != nil {
		return n, left
	}
	return n, nil
}

// deletedNow says whether version v of artifact id is deleted now: a file of it missing is then that delete,
// not a version the store still lists without its files.
func (s *Store) deletedNow(id string, v int) bool {
	m, err := s.get(id)
	if err != nil {
		return errors.Is(err, ErrNotFound)
	}
	_, listed := m.At(v)
	return !listed
}

// ErrLeftOut names what Export couldn't read (ids, or "id vN"); why is in the log, as it names paths here.
type ErrLeftOut []string

func (e ErrLeftOut) Error() string {
	return "Some things couldn't be read, so no backup was made (the server's log says why): " + strings.Join(e, ", ")
}

func (e ErrLeftOut) JaText() string {
	return "読めないものがあったので、バックアップを作りませんでした（理由はサーバーのログにあります）：" + strings.Join(e, "、")
}

// exportVersion adds one version's files. missing is why one of them can't be opened (fs.ErrNotExist: deleted
// meanwhile); the ones already added stay in the zip unlisted, and import never reads what meta doesn't list.
func (s *Store) exportVersion(z *zip.Writer, id string, v VersionInfo) (missing, err error) {
	for _, f := range v.Files {
		src, oerr := os.Open(filepath.Join(s.dir, id, fmt.Sprintf("v%d", v.Version), filepath.FromSlash(f)))
		if oerr != nil {
			return oerr, nil
		}
		err = add(z, fmt.Sprintf("%s/v%d/%s", id, v.Version, f), v.Created, func(w io.Writer) error { _, err := io.Copy(w, src); return err })
		src.Close()
		if err != nil {
			return nil, err
		}
	}
	return nil, nil
}

// exportCommentImages adds the pictures of m's comments. It returns the comments to list: one deleted meanwhile (its
// pictures gone) is left out; one whose pictures can't be read is listed without them, and said (lost).
func (s *Store) exportCommentImages(z *zip.Writer, m *Meta) (list []Comment, lost []string, err error) {
	for _, c := range m.Comments {
		var pics [][]byte
		for i := range c.Images {
			b, err := os.ReadFile(filepath.Join(s.dir, m.ID, commentDir, commentImageName(c.ID, i+1)))
			if err != nil {
				if now, gerr := s.get(m.ID); errors.Is(gerr, ErrNotFound) || gerr == nil && !slices.ContainsFunc(now.Comments, func(x Comment) bool { return x.ID == c.ID }) {
					c.ID = ""
					break
				}
				log.Printf("export: %s: a picture of comment %s left out: %q", m.ID, c.ID, err)
				lost = append(lost, fmt.Sprintf("%s comment %s", m.ID, c.ID))
				pics, c.Images = nil, 0
				if strings.TrimSpace(c.Text) == "" { // nothing left of it: import would refuse the artifact for it
					c.ID = ""
				}
				break
			}
			pics = append(pics, b)
		}
		if c.ID == "" {
			continue
		}
		for i, b := range pics {
			if err := add(z, m.ID+"/"+commentDir+"/"+commentImageName(c.ID, i+1), c.Created, func(w io.Writer) error { _, err := w.Write(b); return err }); err != nil {
				return nil, nil, err
			}
		}
		list = append(list, c)
	}
	return list, lost, nil
}

// ZipVersion writes one version's files under a folder named after the title, for opening as they are.
func (s *Store) ZipVersion(w io.Writer, m *Meta, v VersionInfo) error {
	z := zip.NewWriter(w)
	dir := folderName(m.Title, m.ID)
	for _, f := range v.Files {
		src, err := os.Open(filepath.Join(s.dir, m.ID, fmt.Sprintf("v%d", v.Version), filepath.FromSlash(f)))
		if err != nil {
			return err
		}
		err = add(z, dir+"/"+f, v.Created, func(w io.Writer) error { _, err := io.Copy(w, src); return err })
		src.Close()
		if err != nil {
			return err
		}
	}
	return z.Close()
}

// folderName makes a title safe as one path segment on any system (fallback: the id).
func folderName(title, fallback string) string {
	r := []rune(strings.Map(func(c rune) rune {
		if c < 0x20 || c == 0x7f || strings.ContainsRune(`/\:*?"<>|`, c) {
			return '-'
		}
		return c
	}, strings.TrimSpace(title)))
	s := strings.Trim(strings.TrimSpace(string(r[:min(len(r), 80)])), ".")
	if s == "" {
		return fallback
	}
	return s
}

func add(z *zip.Writer, name string, mod time.Time, write func(io.Writer) error) error {
	method := zip.Deflate
	// Photos, videos and PDFs are compressed already: deflating them only costs time (minutes for videos)
	switch strings.ToLower(filepath.Ext(name)) {
	case ".jpg", ".jpeg", ".png", ".gif", ".webp", ".heic", ".mp4", ".mov", ".m4v", ".webm", ".mp3", ".m4a", ".aac", ".pdf", ".zip":
		method = zip.Store
	}
	w, err := z.CreateHeader(&zip.FileHeader{Name: name, Method: method, Modified: mod})
	if err != nil {
		return err
	}
	return write(w)
}

// ImportResult says what a backup brought in.
type ImportResult struct {
	Added   []string          `json:"added"`   // ids of artifacts added
	Skipped []string          `json:"skipped"` // ids already here: left as they are, whole (none of their versions is added)
	Failed  map[string]string `json:"failed"`  // id: why it wasn't added; the others still were
}

// ErrBadBackup is the whole zip's fault (not a zip, too large): nothing was added.
var ErrBadBackup = errors.New("bad backup")

var ErrNotZip, ErrNoArtifacts = fmt.Errorf("%w: not a zip", ErrBadBackup), fmt.Errorf("%w: no artifacts in it", ErrBadBackup)

// Import adds the artifacts of a backup that aren't here yet. One that is here is left whole: nothing is
// overwritten, and its versions deleted here don't come back. Every artifact is checked as a whole (ids, paths,
// the files meta lists) before any of it is written, and goes in with one rename. One bad artifact is reported
// in Failed and the rest go on.
// keepComments: comments in the backup come along. Only the owner's comments may reach their agent (comments.go),
// so a backup sent by someone else comes without them.
func (s *Store) Import(r io.ReaderAt, size int64, keepComments bool) (*ImportResult, error) {
	return s.ImportContext(context.Background(), r, size, keepComments)
}

// ImportContext is Import that stops once ctx is done (the client went away): before the next artifact, or while
// one's files are copied out (that one isn't added). Those added before stay, and are in the result, with ctx's error.
func (s *Store) ImportContext(ctx context.Context, r io.ReaderAt, size int64, keepComments bool) (*ImportResult, error) {
	if zipDeclared(r, size) > uint64(importMaxEntries) {
		return nil, ErrTooManyFiles
	}
	zc := &zipCounter{ReaderAt: r}
	z, err := zip.NewReader(zc, size)
	zc.parsed = true
	if errors.Is(err, ErrBadBackup) { // zipCounter's
		return nil, err
	} else if err != nil {
		return nil, ErrNotZip
	} else if len(z.File) > importMaxEntries {
		return nil, ErrTooManyFiles
	}
	// Only names meta asks for are ever read, so paths in the zip itself (../x, absolute) are never used.
	byName := map[string]*zip.File{}
	var ids []string
	for _, f := range z.File {
		byName[f.Name] = f
		if id, ok := strings.CutSuffix(f.Name, "/meta.json"); ok && validID(id) {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		return nil, ErrNoArtifacts
	}
	slices.Sort(ids)
	ids = slices.Compact(ids) // a zip can hold one name twice
	res := &ImportResult{Added: []string{}, Skipped: []string{}, Failed: map[string]string{}}
	for _, id := range ids {
		if err := ctx.Err(); err != nil {
			return res, err
		}
		if _, err := s.get(id); err == nil {
			res.Skipped = append(res.Skipped, id)
			continue
		}
		s.mu.Lock()
		err := s.inTheWay(id) // now, not once its files (gigabytes, maybe) are copied out
		s.mu.Unlock()
		if err == nil {
			_, err = s.used(id)
		}
		if err == nil {
			err = s.importOne(ctx, id, byName, keepComments)
		}
		if err != nil {
			if ctx.Err() != nil {
				return res, ctx.Err()
			}
			// Errors from the disk name paths here; and the text can quote the zip's names, so keep it short
			why := []rune(strings.ReplaceAll(err.Error(), s.dir, "<data>"))
			res.Failed[id] = string(why[:min(len(why), 200)])
			log.Printf("import: %s: %q", id, res.Failed[id])
			continue
		}
		res.Added = append(res.Added, id)
	}
	return res, nil
}

// sameAs says whether zip entry zf holds the bytes of file p, read through (a CRC-32 alike isn't the same file;
// and so zf is checked as if it were put back).
func sameAs(ctx context.Context, zf *zip.File, p string) bool {
	r, err := zf.Open()
	if err != nil {
		return false
	}
	defer r.Close()
	f, err := os.Open(p)
	if err != nil {
		return false
	}
	defer f.Close()
	a, b := make([]byte, 64<<10), make([]byte, 64<<10)
	for ctx.Err() == nil { // an import stopped: not read through first (a large video, kept in many versions)
		n, rerr := io.ReadFull(r, a)
		if m, _ := io.ReadFull(f, b[:n]); m != n || !bytes.Equal(a[:n], b[:n]) {
			return false
		}
		if rerr == io.EOF || rerr == io.ErrUnexpectedEOF { // zf read through, its CRC-32 right: f must end too
			_, ferr := f.Read(b[:1])
			return ferr == io.EOF
		} else if rerr != nil {
			return false
		}
	}
	return false
}

func (s *Store) importOne(ctx context.Context, id string, byName map[string]*zip.File, keepComments bool) error {
	var m Meta
	if err := readJSON(byName[id+"/meta.json"], &m); err != nil {
		return err
	}
	if m.ID != id {
		return errors.New("meta.json is for another artifact")
	}
	if len(m.Versions) == 0 {
		return errors.New("meta.json lists no versions")
	}
	if !keepComments {
		m.Comments = nil
		m.Done, m.Kept = false, false // the owner's too: an artifact read in by someone else comes in on their list
	}
	// In one place, whatever the file says
	m.Done = m.Done && !m.Kept
	if err := checkMeta(&m); err != nil { // what publishing allows: List reads every meta
		return err
	}
	if p, err := cleanProject(m.Project); err != nil || p != m.Project {
		return errors.New("bad project name")
	}
	// A file kept into the next version (keep_files) is one file on the disk the backup came from, and in the
	// zip once per version: put back as a link to the earlier one, it takes the room once here too.
	// The same name, size and CRC-32 as the version before: counted once below, and linked only if its bytes are
	// the same (sameAs).
	names := make([]map[string]bool, len(m.Versions))
	for i, v := range m.Versions {
		if len(v.Files) > MaxFiles {
			return fmt.Errorf("v%d: more than %d files", v.Version, MaxFiles)
		}
		names[i] = make(map[string]bool, len(v.Files))
		for _, f := range v.Files {
			names[i][f] = true
		}
	}
	entry := func(i int, f string) *zip.File { return byName[fmt.Sprintf("%s/v%d/%s", id, m.Versions[i].Version, f)] }
	kept := func(i int, f string) bool {
		if i == 0 || !names[i-1][f] {
			return false
		}
		a, b := entry(i, f), entry(i-1, f)
		return a != nil && b != nil && a.CRC32 == b.CRC32 && a.UncompressedSize64 == b.UncompressedSize64
	}
	// Declared sizes are the zip's word (archive/zip fails a file holding more): checked one by one, as a
	// sum of huge ones would wrap around
	var size uint64
	for i, v := range m.Versions {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		for _, f := range v.Files {
			if kept(i, f) {
				continue
			}
			if zf := byName[fmt.Sprintf("%s/v%d/%s", id, v.Version, f)]; zf != nil {
				if zf.UncompressedSize64 > 1<<62-size {
					return errors.New("too large")
				}
				size += zf.UncompressedSize64
			}
		}
	}
	for _, c := range m.Comments {
		size += uint64(c.Images) * CommentImageMax // few (checkMeta) and small (read to that much, below)
	}
	if free, ok := FreeSpace(s.dir); ok && free-int64(size) < DiskSpare {
		return fmt.Errorf("not enough free disk for it (%d MB)", size>>20)
	}
	if m.Version < 0 || m.Version > importMaxVersion || m.LastVersion < 0 || m.LastVersion > importMaxVersion {
		return errors.New("bad version number")
	}
	tmp, err := os.MkdirTemp(filepath.Join(s.dir, ".tmp"), "import-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	room := &RoomWriter{Dir: tmp} // one for the artifact: its files may each be small
	for i, v := range m.Versions {
		if v.Version < 1 || v.Version > importMaxVersion || i > 0 && v.Version <= m.Versions[i-1].Version {
			return fmt.Errorf("bad version number %d", v.Version)
		}
		if len(v.Files) == 0 || !slices.Contains(v.Files, v.Entry) {
			return fmt.Errorf("v%d: its entry is not among its files", v.Version)
		}
		folded := map[string]bool{}
		for _, f := range v.Files {
			p, err := cleanPath(f)
			if err != nil || p != f {
				return fmt.Errorf("v%d: bad file name %q", v.Version, f)
			}
			if k := FoldName(p); folded[k] { // one file on this disk
				return fmt.Errorf("v%d: duplicate file name %q", v.Version, f)
			} else {
				folded[k] = true
			}
			zf := byName[fmt.Sprintf("%s/v%d/%s", id, v.Version, f)]
			if zf == nil {
				return fmt.Errorf("v%d: %q is missing", v.Version, f)
			}
			dst := filepath.Join(tmp, fmt.Sprintf("v%d", v.Version), filepath.FromSlash(p))
			if kept(i, f) && sameAs(ctx, zf, filepath.Join(tmp, fmt.Sprintf("v%d", m.Versions[i-1].Version), filepath.FromSlash(p))) {
				if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
					return err
				}
				if hardLink(filepath.Join(tmp, fmt.Sprintf("v%d", m.Versions[i-1].Version), filepath.FromSlash(p)), dst) == nil {
					continue
				}
				// a disk without hard links: a copy after all, which the room check above didn't count
				if free, ok := FreeSpace(s.dir); ok && free-int64(zf.UncompressedSize64) < DiskSpare {
					return fmt.Errorf("not enough free disk for it (%d MB more)", zf.UncompressedSize64>>20)
				}
			}
			if err := extract(ctx, zf, dst, room); err != nil {
				return err
			}
		}
	}
	for _, c := range m.Comments {
		for i := range c.Images {
			name := commentImageName(c.ID, i+1)
			b, err := readCommentImage(byName[id+"/"+commentDir+"/"+name])
			if err != nil {
				return fmt.Errorf("a picture of comment %s: %w", c.ID, err)
			}
			if err := os.MkdirAll(filepath.Join(tmp, commentDir), 0o700); err != nil {
				return err
			}
			if err := os.WriteFile(filepath.Join(tmp, commentDir, name), b, 0o600); err != nil {
				return err
			}
		}
	}
	reconcileDone(&m) // a backup made before export did this
	// The latest is the last version listed; numbers are never reused (see LastVersion)
	l := m.Versions[len(m.Versions)-1]
	if m.Version > l.Version { // the latest was deleted: its number stays used
		m.LastVersion = max(m.LastVersion, m.Version)
	}
	m.Version, m.Entry, m.Files, m.CreatedBy = l.Version, l.Entry, l.Files, l.CreatedBy
	// As Publish would: an empty title becomes the entry's name. created_by and times are kept:
	// this restores your own backup (anyone on the tailnet can import, as anyone can publish).
	if m.Title = strings.TrimSpace(m.Title); m.Title == "" {
		m.Title = l.Entry
	}
	if err := writeJSONAtomic(filepath.Join(tmp, "meta.json"), &m); err != nil {
		return err
	}
	if err := syncTree(tmp); err != nil { // on the disk before it's renamed into the data folder
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil { // the client left while this was written: told stopped, it adds nothing more
		return err
	}
	dir := filepath.Join(s.dir, id)
	if _, err := os.Stat(filepath.Join(dir, "meta.json")); err == nil {
		return errors.New("already here") // published meanwhile; ids are random, so this is all but impossible
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err // can't tell: never remove what may be an artifact
	}
	// Deleted here after this backup was made: the numbers it used since stay used too. Under the lock: it may have
	// been put back from the trash, published to and deleted again while the files were copied.
	last := m.LastVersion
	if gone, err := s.used(id); err != nil {
		return err
	} else if gone > l.Version {
		last = max(last, gone)
	}
	// Joins a project spelled the same but for case, as one here now spells it
	if p := s.projectSpelling(m.Project, id, Device{}); p != m.Project || last != m.LastVersion {
		m.Project, m.LastVersion = p, last
		if err := writeJSONAtomic(filepath.Join(tmp, "meta.json"), &m); err != nil {
			return err
		}
	}
	// A folder without meta and without files is what a crash mid-publish once left. One with files is left
	if err := s.inTheWay(id); err != nil {
		return err
	}
	if err := s.forget(id, 0); err != nil { // of a folder of it moved out by hand: they'd show versions published from here on
		return err
	}
	if err := os.RemoveAll(dir); err != nil {
		return err
	}
	if err := os.Rename(tmp, dir); err != nil {
		return err
	}
	if err := syncDir(s.dir); err != nil { // the rename; it's in place, so not an error
		log.Printf("import: sync %s: %v", id, err)
	}
	return nil
}

// readCommentImage reads a picture of a comment from a backup, held to what writing one is.
func readCommentImage(f *zip.File) ([]byte, error) {
	if f == nil {
		return nil, errors.New("missing")
	}
	r, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer r.Close()
	b, err := io.ReadAll(io.LimitReader(r, CommentImageMax+1))
	if err != nil {
		return nil, err
	}
	return b, checkCommentImage(b)
}

func readJSON(f *zip.File, v any) error {
	if f == nil {
		return errors.New("meta.json is missing")
	}
	r, err := f.Open()
	if err != nil {
		return err
	}
	defer r.Close()
	// Room for indenting: older backups' meta.json is indented, up to ~3.3x its compact size for short names.
	// checkMeta then holds it to metaMax, as publishing does.
	b, err := io.ReadAll(io.LimitReader(r, int64(4*metaMax)+1))
	if err != nil {
		return err
	}
	if len(b) > 4*metaMax {
		return errors.New("meta.json is too large")
	}
	return json.Unmarshal(b, v)
}

// extract copies one file out, until ctx is done. archive/zip fails a file that holds more than it declares,
// and the declared sizes were checked against the limit.
func extract(ctx context.Context, f *zip.File, dst string, room *RoomWriter) error {
	if f.FileInfo().IsDir() {
		return fmt.Errorf("%s is not a file", f.Name)
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
		return err
	}
	r, err := f.Open()
	if err != nil {
		return err
	}
	defer r.Close()
	w, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	room.W = w
	_, err = io.Copy(CtxWriter{Ctx: ctx, W: room}, r)
	if cerr := w.Close(); err == nil {
		err = cerr
	}
	return err
}

// ExportTo writes a backup of the data folder dir to a new file (never over an older backup), or stdout for "-"
// (artitail -export). The file is written under a temp name beside it (<name>.<n>.part), synced, then linked to
// name: one cut short (^C, a full disk, a crash) never leaves a zip that looks done, nor one that stops the next run.
// Not NewStore: that clears .tmp, which the running service may be uploading into.
// Reading alongside it is safe: it writes meta and versions with renames.
func ExportTo(dir, name string) error {
	s := &Store{dir: filepath.Clean(dir)}
	var n int
	var err error
	if name == "-" {
		n, err = s.Export(os.Stdout)
	} else if _, err = os.Lstat(name); err == nil { // said now, not after minutes of work
		return &fs.PathError{Op: "export", Path: name, Err: fs.ErrExist}
	} else {
		var f *os.File
		if f, err = os.CreateTemp(filepath.Dir(name), filepath.Base(name)+".*.part"); err != nil {
			return err
		}
		defer os.Remove(f.Name())
		var w io.Writer = f
		if sameDisk(dir, filepath.Dir(name)) { // the service writes there meanwhile: its room is left to it
			w = &RoomWriter{Dir: filepath.Dir(name), Spare: exportSpare, W: f}
		}
		if n, err = s.Export(w); err == nil {
			err = f.Sync()
		}
		if cerr := f.Close(); err == nil {
			err = cerr
		}
		if err == nil {
			err = linkNew(f.Name(), name)
		}
	}
	if err == nil {
		fmt.Fprintf(os.Stderr, "%d artifacts\n", n) // 0 says the data dir was wrong
	}
	return err
}

// Left free on the data's own disk by an export to it, as the server's leaves (mcpSpare). Another disk may be filled.
const exportSpare = 256 << 20

func sameDisk(a, b string) bool {
	x, err1 := os.Stat(a)
	y, err2 := os.Stat(b)
	return err1 == nil && err2 == nil && x.Sys().(*syscall.Stat_t).Dev == y.Sys().(*syscall.Stat_t).Dev
}

// hardLink is os.Link; a test makes it fail as on exFAT.
var hardLink = os.Link

// linkNew gives file tmp the name name, never over another file. A disk without hard links (exFAT, FAT)
// renames it instead, over an empty file made just before with O_EXCL: the name is claimed first, so it never
// goes over one made meanwhile (exFAT has no RENAME_EXCL either).
func linkNew(tmp, name string) error {
	err := hardLink(tmp, name)
	if err != nil && !errors.Is(err, fs.ErrExist) {
		var f *os.File
		if f, err = os.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600); err == nil {
			f.Close()
			if err = os.Rename(tmp, name); err != nil {
				os.Remove(name)
			}
		}
	}
	return err
}

// ImportFrom adds a backup from a file on this Mac: no size limit but the disk's (see Import).
func ImportFrom(s *Store, name string) error {
	f, err := os.Open(name)
	if err != nil {
		return err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return err
	}
	res, err := s.Import(f, st.Size(), true) // the owner, at the Mac
	if err != nil {
		return err
	}
	fmt.Fprintf(os.Stderr, "%d added, %d already here (left as they are), %d failed\n", len(res.Added), len(res.Skipped), len(res.Failed))
	for id, why := range res.Failed {
		fmt.Fprintf(os.Stderr, "  %s: %s\n", id, why)
	}
	if len(res.Failed) > 0 { // a script restoring a backup must not take this for done
		return fmt.Errorf("%d artifacts were not imported", len(res.Failed))
	}
	return nil
}

// Size is about what a backup of the artifacts takes: what their folders hold (files, metas and thumbnails).
func (s *Store) Size() int64 {
	var n int64
	filepath.WalkDir(s.dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() && p != s.dir && strings.HasPrefix(d.Name(), ".") {
			return filepath.SkipDir // .tmp: uploads and backups being made
		}
		if fi, err := d.Info(); err == nil && fi.Mode().IsRegular() {
			n += fi.Size()
		}
		return nil
	})
	return n
}

// CtxWriter fails once Ctx is done, so a backup nobody waits for any more stops being built.
type CtxWriter struct {
	Ctx context.Context
	W   io.Writer
}

func (c CtxWriter) Write(p []byte) (int, error) {
	if err := c.Ctx.Err(); err != nil {
		return 0, err
	}
	return c.W.Write(p)
}
