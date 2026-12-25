package store

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
)

const badID = "0123456789ab"

func backupMeta(id string, edit func(*Meta), files ...string) string {
	m := Meta{ID: id, Title: "T", Version: 1, Entry: files[0], Files: files,
		Versions: []VersionInfo{{Version: 1, Entry: files[0], Files: files}}}
	if edit != nil {
		edit(&m)
	}
	b, _ := json.Marshal(m)
	return string(b)
}

func buildZip(entries map[string]string) []byte {
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	for name, body := range entries {
		w, _ := z.Create(name)
		w.Write([]byte(body))
	}
	z.Close()
	return buf.Bytes()
}

func TestImportRefusesBadArtifacts(t *testing.T) {
	const id, good = badID, "ffffffffffff"
	for name, entries := range map[string]map[string]string{
		"a path out of the artifact": {id + "/meta.json": backupMeta(id, nil, "../../../../evil.html"), id + "/v1/../../../../evil.html": "x"},
		"a hidden file":              {id + "/meta.json": backupMeta(id, nil, ".git/config"), id + "/v1/.git/config": "x"},
		"a listed file missing":      {id + "/meta.json": backupMeta(id, nil, "index.html")},
		"meta of another artifact":   {id + "/meta.json": backupMeta("ba9876543210", nil, "index.html"), id + "/v1/index.html": "x"},
		"not json":                   {id + "/meta.json": "{", id + "/v1/index.html": "x"},
		"a huge version number":      {id + "/meta.json": backupMeta(id, func(m *Meta) { m.LastVersion = 1 << 62 }, "index.html"), id + "/v1/index.html": "x"},
		"a long missing name":        {id + "/meta.json": backupMeta(id, nil, strings.Repeat("a", 100_000)+".html")},
		"a huge title":               {id + "/meta.json": backupMeta(id, func(m *Meta) { m.Title = strings.Repeat("t", 70_000) }, "index.html"), id + "/v1/index.html": "x"},
		"a bad project":              {id + "/meta.json": backupMeta(id, func(m *Meta) { m.Project = "a\nb" }, "index.html"), id + "/v1/index.html": "x"},
		"versions out of order":      {id + "/meta.json": backupMeta(id, func(m *Meta) { m.Versions = append(m.Versions, m.Versions[0]) }, "index.html"), id + "/v1/index.html": "x"},
	} {
		s := newTestStore(t)
		// A good artifact after the bad one (ids are taken in order) still goes in
		entries[good+"/meta.json"] = backupMeta(good, nil, "index.html")
		entries[good+"/v1/index.html"] = "ok"
		z := buildZip(entries)
		res, err := s.Import(bytes.NewReader(z), int64(len(z)), true)
		if err != nil || res.Failed[id] == "" || len(res.Added) != 1 || res.Added[0] != good {
			t.Errorf("%s: %v %+v", name, err, res)
		}
		if n := len([]rune(res.Failed[id])); n > 200 {
			t.Errorf("%s: a %d-character reason", name, n)
		}
		if strings.Contains(res.Failed[id], s.dir) {
			t.Errorf("%s: the reason names a path here: %s", name, res.Failed[id])
		}
		if _, err := os.Stat(filepath.Join(s.dir, id)); err == nil {
			t.Errorf("%s: left the artifact behind", name)
		}
		if _, err := os.Stat(filepath.Join(filepath.Dir(s.dir), "evil.html")); err == nil {
			t.Errorf("%s: wrote outside the store", name)
		}
	}
}

func TestImportRefusesBadZips(t *testing.T) {
	for name, b := range map[string][]byte{
		"not a zip":    []byte("not a zip"),
		"no artifacts": buildZip(map[string]string{"../meta.json": "{}"}),
	} {
		s := newTestStore(t)
		if _, err := s.Import(bytes.NewReader(b), int64(len(b)), true); !errors.Is(err, ErrBadBackup) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// Sizes are checked per artifact against the free disk: a backup may be bigger than any limit, an artifact
// may not take the disk. A declared size near 2^64, summed naively, would wrap to almost nothing.
func TestImportChecksEachArtifactsSize(t *testing.T) {
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	w, _ := z.CreateRaw(&zip.FileHeader{Name: badID + "/v1/a.html", Method: zip.Store, UncompressedSize64: 1 << 30})
	w.Write(nil)
	w, _ = z.CreateRaw(&zip.FileHeader{Name: badID + "/v1/b.html", Method: zip.Store, UncompressedSize64: 1<<64 - 1<<30})
	w.Write(nil)
	w, _ = z.Create(badID + "/meta.json")
	w.Write([]byte(backupMeta(badID, nil, "a.html", "b.html")))
	z.Close()
	s := newTestStore(t)
	res, err := s.Import(bytes.NewReader(buf.Bytes()), int64(buf.Len()), true)
	if err != nil || len(res.Added) != 0 || !strings.Contains(res.Failed[badID], "large") {
		t.Errorf("a size lie: %v %+v", err, res)
	}

	defer func(d int64) { DiskSpare = d }(DiskSpare)
	DiskSpare = 1 << 62
	b := buildZip(map[string]string{badID + "/meta.json": backupMeta(badID, nil, "index.html"), badID + "/v1/index.html": "x"})
	res, err = s.Import(bytes.NewReader(b), int64(len(b)), true)
	if err != nil || len(res.Added) != 0 || !strings.Contains(res.Failed[badID], "free disk") {
		t.Errorf("no room: %v %+v", err, res)
	}
}

func TestImportRestoresOddButValid(t *testing.T) {
	s := newTestStore(t)
	id := badID
	// A crash mid-publish leaves a folder without meta; a blank title is what MCP may have stored
	os.MkdirAll(filepath.Join(s.dir, id, "v1"), 0o755)
	z := buildZip(map[string]string{
		id + "/meta.json":     backupMeta(id, func(m *Meta) { m.Title = "  " }, "index.html"),
		id + "/meta.json ":    "", // not a meta name
		id + "/v1/index.html": "x",
	})
	// The same meta twice in one zip
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	zr, _ := zip.NewReader(bytes.NewReader(z), int64(len(z)))
	for _, f := range zr.File {
		zw.Copy(f)
	}
	w, _ := zw.Create(id + "/meta.json")
	w.Write([]byte(backupMeta(id, func(m *Meta) { m.Title = "  " }, "index.html")))
	zw.Close()
	res, err := s.Import(bytes.NewReader(buf.Bytes()), int64(buf.Len()), true)
	if err != nil || len(res.Added) != 1 || len(res.Skipped) != 0 || len(res.Failed) != 0 {
		t.Fatalf("%v %+v", err, res)
	}
	if m, _ := s.Get(id); m.Title != "index.html" {
		t.Fatalf("title: %q", m.Title)
	}
}

// cancelOn calls cancel once it has read mark.
type cancelOn struct {
	io.ReaderAt
	mark   string
	cancel func()
}

func (c cancelOn) ReadAt(p []byte, off int64) (int, error) {
	n, err := c.ReaderAt.ReadAt(p, off)
	if bytes.Contains(p[:n], []byte(c.mark)) {
		c.cancel()
	}
	return n, err
}

// An import whose client went away stops: the artifact being copied out isn't added, and none after it is tried.
// Those added before stay.
func TestImportStopsWhenClientGoes(t *testing.T) {
	ids := []string{badID, "aaaaaaaaaaaa", "ffffffffffff"}
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	for _, id := range ids {
		w, _ := z.Create(id + "/meta.json")
		io.WriteString(w, backupMeta(id, nil, "a.txt"))
		w, _ = z.CreateHeader(&zip.FileHeader{Name: id + "/v1/a.txt", Method: zip.Store})
		io.WriteString(w, "file of "+id)
	}
	w, _ := z.CreateHeader(&zip.FileHeader{Name: "pad", Method: zip.Store}) // past the zip's end that is read first
	w.Write(make([]byte, 70<<10))
	z.Close()
	s := newTestStore(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	r := cancelOn{bytes.NewReader(buf.Bytes()), "file of " + ids[1], cancel}
	res, err := s.ImportContext(ctx, r, int64(buf.Len()), true)
	if !errors.Is(err, context.Canceled) || res == nil || !slices.Equal(res.Added, ids[:1]) || len(res.Failed) != 0 {
		t.Fatalf("%v %+v", err, res)
	}
	for _, id := range ids[1:] {
		if _, err := s.Get(id); err == nil {
			t.Errorf("%s was added", id)
		}
	}
	if left, _ := os.ReadDir(filepath.Join(s.dir, ".tmp")); len(left) != 0 {
		t.Errorf("left in .tmp: %v", left)
	}
}

// A client that goes away once an artifact is copied out, while it is synced, adds nothing: the import was
// told stopped, so nothing goes in after that.
func TestImportStopsBeforeItCommits(t *testing.T) {
	const id = "aaaaaaaaaaaa"
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	w, _ := z.Create(id + "/meta.json")
	io.WriteString(w, backupMeta(id, nil, "a.txt"))
	w, _ = z.Create(id + "/v1/a.txt")
	io.WriteString(w, "x")
	z.Close()
	s := newTestStore(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	defer func(f func(*os.File) error) { fsync = f }(fsync)
	fsync = func(f *os.File) error { cancel(); return nil }
	if _, err := s.ImportContext(ctx, bytes.NewReader(buf.Bytes()), int64(buf.Len()), true); !errors.Is(err, context.Canceled) {
		t.Errorf("%v", err)
	}
	if _, err := s.Get(id); err == nil {
		t.Error("added after the client left")
	}
}

// What publishing and editing allow is what a backup restores: the same limits on both sides.
func TestPublishedCanBeRestored(t *testing.T) {
	s := newTestStore(t)
	put := func(in *Meta, files ...string) (*Meta, error) {
		return s.Publish(in, func(put func(string, io.Reader) error) error {
			for _, f := range files {
				if err := put(f, strings.NewReader("x")); err != nil {
					return err
				}
			}
			return nil
		})
	}
	long := strings.Repeat("あ", MetaMaxText/3+1)
	if _, err := put(&Meta{Title: "t", Description: long}, "a.html"); err == nil {
		t.Error("published a description import refuses")
	}
	m, err := put(&Meta{Title: "  spaced  ", Tags: []string{" a ", "a", ""}, Description: strings.Repeat("あ", MetaMaxText/3-100)}, "a.html")
	if err != nil {
		t.Fatal(err)
	}
	if m.Title != "spaced" || len(m.Tags) != 1 || m.Tags[0] != "a" {
		t.Errorf("not tidied as an edit would: %q %q", m.Title, m.Tags)
	}
	if _, err := s.Edit(m.ID, Device{}, nil, &long, nil, nil, nil); err == nil {
		t.Error("edited to a description import refuses")
	}
	// One file typed in two Unicode forms is one file on this disk
	if _, err := put(&Meta{Title: "t"}, "café.html", "café.html"); err == nil {
		t.Error("café twice")
	}
	var buf bytes.Buffer
	if _, err := s.Export(&buf); err != nil {
		t.Fatal(err)
	}
	s2 := newTestStore(t)
	res, err := s2.Import(bytes.NewReader(buf.Bytes()), int64(buf.Len()), true)
	if err != nil || len(res.Added) != 1 || len(res.Failed) != 0 {
		t.Errorf("restore: %v %+v", err, res)
	}
}

// artitail -import: a backup from a file on this Mac
func TestImportFrom(t *testing.T) {
	s := newTestStore(t)
	s.Publish(&Meta{Title: "t"}, func(put func(string, io.Reader) error) error { return put("a.html", strings.NewReader("x")) })
	zipFile := filepath.Join(t.TempDir(), "b.zip")
	if err := ExportTo(s.dir, zipFile); err != nil {
		t.Fatal(err)
	}
	s2 := newTestStore(t)
	if err := ImportFrom(s2, zipFile); err != nil {
		t.Fatal(err)
	}
	if l, _ := s2.List("", "", ""); len(l) != 1 {
		t.Errorf("%d restored", len(l))
	}
}

func TestFolderName(t *testing.T) {
	for in, want := range map[string]string{"": "id", " .. ": "id", "日本語 の題": "日本語 の題", "a/b\\c": "a-b-c", strings.Repeat("あ", 100): strings.Repeat("あ", 80)} {
		if got := folderName(in, "id"); got != want {
			t.Errorf("folderName(%q) = %q, want %q", in, got, want)
		}
	}
}

// A meta just under the limit (compact, as checkMeta measures it) is restored: from a backup made now, and
// from an older one whose meta.json is indented, which makes it larger than the limit.
func TestBackupNearMetaLimit(t *testing.T) {
	defer func(m int) { metaMax = m }(metaMax)
	metaMax = 4096
	s := newTestStore(t)
	m, err := s.Publish(&Meta{Title: "t"}, func(put func(string, io.Reader) error) error {
		for i := range 120 {
			if err := put(fmt.Sprintf("f%03d.txt", i), strings.NewReader("x")); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	compact, _ := json.Marshal(m)
	indented, _ := json.MarshalIndent(m, "", "  ")
	if len(compact) > metaMax || len(indented) <= metaMax {
		t.Fatalf("not near the limit: %d compact, %d indented", len(compact), len(indented))
	}
	var zipped bytes.Buffer
	if _, err := s.Export(&zipped); err != nil {
		t.Fatal(err)
	}
	old := map[string]string{m.ID + "/meta.json": string(indented)}
	for _, f := range m.Files {
		old[m.ID+"/v1/"+f] = "x"
	}
	for name, z := range map[string][]byte{"made now": zipped.Bytes(), "indented": buildZip(old)} {
		s2 := newTestStore(t)
		if res, err := s2.Import(bytes.NewReader(z), int64(len(z)), true); err != nil || len(res.Added) != 1 {
			t.Errorf("%s: %v %+v", name, err, res)
		}
	}
}

// A restored comment is never addressed by a version that isn't there: it moves to the next one, or opens again.
func TestRestoredCommentsNameVersionsThatExist(t *testing.T) {
	// A backup made before export reconciled them: done in v2 and v4, of which only v1 and v3 are in it
	z := buildZip(map[string]string{
		badID + "/meta.json": backupMeta(badID, func(m *Meta) {
			m.Version, m.LastVersion = 3, 4
			m.Versions = []VersionInfo{{Version: 1, Entry: "a.html", Files: []string{"a.html"}}, {Version: 3, Entry: "a.html", Files: []string{"a.html"}}}
			m.Comments = []Comment{{ID: "0000000a", Version: 1, Text: "x", DoneIn: 2}, {ID: "0000000b", Version: 1, Text: "y", DoneIn: 4}}
		}, "a.html"),
		badID + "/v1/a.html": "1", badID + "/v3/a.html": "3",
	})
	s := newTestStore(t)
	if res, err := s.Import(bytes.NewReader(z), int64(len(z)), true); err != nil || len(res.Added) != 1 {
		t.Fatalf("import: %v %+v", err, res)
	}
	if m, _ := s.Get(badID); m.Comments[0].DoneIn != 3 || m.Comments[1].DoneIn != 0 {
		t.Errorf("restored: %+v", m.Comments)
	}

	// Export leaves out a version whose files are gone: what it addressed isn't addressed in the backup;
	// one the owner marked done still is
	m := publish(t, s, "", map[string]string{"a.html": "1"})
	publish(t, s, m.ID, map[string]string{"a.html": "2"})
	c, _ := s.AddComment(m.ID, "", 1, Spot{}, "fix", "me")
	s.SetCommentDone(m.ID, c.Comments[0].ID, true)
	c, _ = s.AddComment(m.ID, "", 1, Spot{}, "fix", "me")
	s.change(m.ID, func(m *Meta) error { m.Comments[1].DoneIn = 2; return nil }) // v2 addressed it
	os.RemoveAll(filepath.Join(s.dir, m.ID, "v2"))
	var buf bytes.Buffer
	s.Export(&buf)
	zr, _ := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	var out Meta
	for _, f := range zr.File {
		if f.Name == m.ID+"/meta.json" {
			readJSON(f, &out)
		}
	}
	if len(out.Comments) != 2 || out.Comments[0].DoneIn != 1 || !out.Comments[0].ByHand || out.Comments[1].DoneIn != 0 {
		t.Errorf("exported: %+v", out.Comments)
	}
}

type readCount struct {
	io.ReaderAt
	n int64
}

func (r *readCount) ReadAt(p []byte, off int64) (int, error) {
	n, err := r.ReaderAt.ReadAt(p, off)
	r.n += int64(n)
	return n, err
}

// A zip with too many entries is refused before its whole directory is read (and held in memory); one with
// more than a 16-bit count (zip64) still goes in.
func TestImportCapsEntriesFirst(t *testing.T) {
	entries := map[string]string{badID + "/meta.json": backupMeta(badID, nil, "index.html"), badID + "/v1/index.html": "x"}
	for i := range 70_000 {
		entries[fmt.Sprintf("junk/%d", i)] = ""
	}
	z := buildZip(entries)
	s := newTestStore(t)
	if res, err := s.Import(bytes.NewReader(z), int64(len(z)), true); err != nil || len(res.Added) != 1 {
		t.Fatalf("70,000 entries: %v %+v", err, res)
	}

	defer func(n int) { importMaxEntries = n }(importMaxEntries)
	importMaxEntries = 10
	r := &readCount{ReaderAt: bytes.NewReader(z)}
	s2 := newTestStore(t)
	if _, err := s2.Import(r, int64(len(z)), true); !errors.Is(err, ErrBadBackup) || r.n > 256<<10 {
		t.Errorf("read %d bytes of a %d-byte zip: %v", r.n, len(z), err)
	}
}

// A zip whose headers have the longest names, extra fields and comments (archive/zip keeps all three) is refused
// before it reads more than importMaxDir of them: 393 MB of them took 640 MB.
func TestImportCapsDirectoryBytes(t *testing.T) {
	const n, l = 20, 0xffff
	le := binary.LittleEndian
	var z []byte
	for range n {
		h := append([]byte("PK\x01\x02"), make([]byte, 42)...)
		le.PutUint16(h[28:], l) // name, extra, comment
		le.PutUint16(h[30:], l)
		le.PutUint16(h[32:], l)
		extra := append([]byte{0xfe, 0xca, 0xfb, 0xff}, make([]byte, l-4)...)
		z = slices.Concat(z, h, bytes.Repeat([]byte("a"), l), extra, bytes.Repeat([]byte("c"), l))
	}
	end := append([]byte("PK\x05\x06"), make([]byte, 18)...)
	le.PutUint16(end[8:], n)
	le.PutUint16(end[10:], n)
	le.PutUint32(end[12:], uint32(len(z)))
	z = append(z, end...)

	defer func(n int64) { importMaxDir = n }(importMaxDir)
	importMaxDir = 1 << 20
	s := newTestStore(t)
	r := &readCount{ReaderAt: bytes.NewReader(z)}
	if _, err := s.Import(r, int64(len(z)), true); !errors.Is(err, errDirTooLarge) || r.n > 2<<20 {
		t.Errorf("read %d bytes of a %d-byte zip: %v", r.n, len(z), err)
	}
}

// tailReader is a file of size bytes: zeros, then tail.
type tailReader struct {
	size int64
	tail []byte
}

func (r tailReader) ReadAt(p []byte, off int64) (int, error) {
	start := r.size - int64(len(r.tail))
	for i := range p {
		if o := off + int64(i); o >= start && o < r.size {
			p[i] = r.tail[o-start]
		} else {
			p[i] = 0
		}
	}
	if off+int64(len(p)) > r.size {
		return int(max(r.size-off, 0)), io.EOF
	}
	return len(p), nil
}

// A zip64 end record declaring more files than the limit is refused before archive/zip makes room for them all
// (8 bytes each, up to the zip's size / 30, before it reads one header).
func TestImportRefusesDeclaredCountFirst(t *testing.T) {
	const size, declared = 8 << 30, 100_000_000
	le := binary.LittleEndian
	p := uint64(size - 98) // where the zip64 end record is: then its locator, then the end record
	end64 := append([]byte("PK\x06\x06"), make([]byte, 52)...)
	le.PutUint64(end64[4:], 44)
	le.PutUint64(end64[24:], declared)
	le.PutUint64(end64[32:], declared)
	le.PutUint64(end64[48:], p) // the directory "starts" there: inside the file
	loc := append([]byte("PK\x06\x07"), make([]byte, 16)...)
	le.PutUint64(loc[8:], p)
	le.PutUint32(loc[16:], 1)
	end := append([]byte("PK\x05\x06"), make([]byte, 18)...)
	le.PutUint16(end[8:], 0xffff)
	le.PutUint16(end[10:], 0xffff)
	le.PutUint32(end[12:], 0xffffffff)
	le.PutUint32(end[16:], 0xffffffff)
	r := tailReader{size, slices.Concat(end64, loc, end)}

	s := newTestStore(t)
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	_, err := s.Import(r, size, true)
	runtime.ReadMemStats(&after)
	if !errors.Is(err, ErrTooManyFiles) || after.TotalAlloc-before.TotalAlloc > 64<<20 {
		t.Errorf("%v, after allocating %d MB", err, (after.TotalAlloc-before.TotalAlloc)>>20)
	}
}

// Where a hard link can't be made (exFAT, FAT), the file is renamed instead, never over another. LINKNEW_DISK:
// a folder on such a disk (a mounted exFAT image, say) to try it on; else this one fails as there.
func TestLinkNewWithoutHardLinks(t *testing.T) {
	d := t.TempDir()
	if disk := os.Getenv("LINKNEW_DISK"); disk != "" {
		d, _ = os.MkdirTemp(disk, "linknew-")
		defer os.RemoveAll(d)
	} else {
		defer func(f func(string, string) error) { hardLink = f }(hardLink)
		hardLink = func(string, string) error { return syscall.ENOTSUP }
	}
	tmp, name, taken := filepath.Join(d, "x.part"), filepath.Join(d, "x"), filepath.Join(d, "taken")
	os.WriteFile(tmp, []byte("new"), 0o600)
	os.WriteFile(taken, []byte("older"), 0o600)
	if err := linkNew(tmp, taken); !errors.Is(err, fs.ErrExist) {
		t.Errorf("over another: %v", err)
	}
	if b, _ := os.ReadFile(taken); string(b) != "older" {
		t.Errorf("the other is now %q", b)
	}
	if err := linkNew(tmp, name); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(tmp); err == nil {
		t.Error("still under its temp name")
	}
	if b, _ := os.ReadFile(name); string(b) != "new" {
		t.Errorf("renamed: %q", b)
	}
}

// A file kept into later versions (keep_files) is one file on disk; restored, it is one again (links), so a backup
// goes back into the room it was made from. One of the same name that changed is its own file.
func TestImportKeepsKeptFilesOne(t *testing.T) {
	s, err := NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	pub := func(id string, files map[string]string) *Meta {
		m, err := s.Publish(&Meta{ID: id, Title: "t", KeepFiles: id != ""}, func(put func(string, io.Reader) error) error {
			for name, body := range files {
				if err := put(name, strings.NewReader(body)); err != nil {
					return err
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		return m
	}
	big := strings.Repeat("v", 1<<20)
	x, y := crcTwins() // data.json changed to one of its size and CRC-32: still its own file
	m := pub("", map[string]string{"video.mp4": big, "index.html": "1", "data.json": x})
	for i := range 4 {
		m = pub(m.ID, map[string]string{"index.html": fmt.Sprint(i + 2)})
	}
	m = pub(m.ID, map[string]string{"data.json": y}) // same name, new content
	var zipped bytes.Buffer
	if _, err := s.Export(&zipped); err != nil {
		t.Fatal(err)
	}
	defer func(f func(string) (int64, bool)) { FreeSpace = f }(FreeSpace)
	FreeSpace = func(string) (int64, bool) { return DiskSpare + 2<<20, true } // room for the video once, not six times
	d, err := NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if res, err := d.Import(bytes.NewReader(zipped.Bytes()), int64(zipped.Len()), true); err != nil || len(res.Added) != 1 {
		t.Fatalf("%+v %v", res, err)
	}
	inode := func(v int, f string) uint64 {
		st, err := os.Stat(filepath.Join(d.dir, m.ID, fmt.Sprintf("v%d", v), f))
		if err != nil {
			t.Fatal(err)
		}
		return st.Sys().(*syscall.Stat_t).Ino
	}
	read := func(v int, f string) string {
		b, _ := os.ReadFile(filepath.Join(d.dir, m.ID, fmt.Sprintf("v%d", v), f))
		return string(b)
	}
	for v := 2; v <= 6; v++ {
		if inode(v, "video.mp4") != inode(1, "video.mp4") || read(v, "video.mp4") != big {
			t.Errorf("v%d: the video isn't the one file", v)
		}
	}
	if inode(6, "data.json") == inode(5, "data.json") || read(6, "data.json") != y || read(5, "data.json") != x || read(6, "index.html") != "5" {
		t.Errorf("a changed file: %q %q %q", read(5, "data.json"), read(6, "data.json"), read(6, "index.html"))
	}
}

// crcTwins are two texts of one size and CRC-32 (a birthday search)
func crcTwins() (string, string) {
	seen := map[uint32]string{}
	for i := uint64(0); ; i++ {
		s := fmt.Sprintf("%016x", i*0x9e3779b97f4a7c15)
		if o, ok := seen[crc32.ChecksumIEEE([]byte(s))]; ok && o != s {
			return o, s
		}
		seen[crc32.ChecksumIEEE([]byte(s))] = s
	}
}

// An import is watched as it is written, across its files: each may be small.
func TestImportStopsWhenDiskFills(t *testing.T) {
	s, err := NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Publish(&Meta{Title: "t"}, func(put func(string, io.Reader) error) error {
		for i := range 16 {
			if err := put(fmt.Sprintf("f%d.bin", i), strings.NewReader(strings.Repeat("x", 512))); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	var zipped bytes.Buffer
	if _, err := s.Export(&zipped); err != nil {
		t.Fatal(err)
	}
	defer func(f func(string) (int64, bool), every int64) { FreeSpace, roomEvery = f, every }(FreeSpace, roomEvery)
	roomEvery = 1 << 10
	calls := 0
	FreeSpace = func(string) (int64, bool) { // room at the check before; gone while it is written
		if calls++; calls == 1 {
			return DiskSpare + 1<<30, true
		}
		return DiskSpare - 1, true
	}
	d, err := NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	res, _ := d.Import(bytes.NewReader(zipped.Bytes()), int64(zipped.Len()), true)
	if res == nil || len(res.Added) != 0 || len(res.Failed) != 1 {
		t.Fatalf("%+v", res)
	}
	if left, _ := os.ReadDir(filepath.Join(d.dir, ".tmp")); len(left) != 0 {
		t.Errorf(".tmp holds %d", len(left))
	}
}

// Done comes back with a backup the owner reads in; one read in by someone else comes in on their list
func TestDoneRestored(t *testing.T) {
	s := newTestStore(t)
	m, err := s.Publish(&Meta{Title: "t"}, func(put func(string, io.Reader) error) error { return put("a.html", strings.NewReader("x")) })
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetDone(m.ID, m.Version, true); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if _, err := s.Export(&buf); err != nil {
		t.Fatal(err)
	}
	for _, owner := range []bool{true, false} {
		s2 := newTestStore(t)
		if _, err := s2.Import(bytes.NewReader(buf.Bytes()), int64(buf.Len()), owner); err != nil {
			t.Fatal(err)
		}
		if got, _ := s2.Get(m.ID); got.Done != owner {
			t.Errorf("read in by the owner %v: done %v", owner, got.Done)
		}
	}
}

// Kept, as done: with the owner's backup only
func TestKeptRestored(t *testing.T) {
	s := newTestStore(t)
	m, err := s.Publish(&Meta{Title: "t"}, func(put func(string, io.Reader) error) error { return put("a.html", strings.NewReader("x")) })
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetKept(m.ID, true); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if _, err := s.Export(&buf); err != nil {
		t.Fatal(err)
	}
	for _, owner := range []bool{true, false} {
		s2 := newTestStore(t)
		if _, err := s2.Import(bytes.NewReader(buf.Bytes()), int64(buf.Len()), owner); err != nil {
			t.Fatal(err)
		}
		if got, _ := s2.Get(m.ID); got.Kept != owner {
			t.Errorf("read in by the owner %v: kept %v", owner, got.Kept)
		}
	}
}

// An artifact is in one place: every move, from each, and a new version (a kept one stays, a done one is back)
func TestOnePlace(t *testing.T) {
	s := newTestStore(t)
	pub := func(id string) *Meta {
		t.Helper()
		m, err := s.Publish(&Meta{ID: id, Title: "t"}, func(put func(string, io.Reader) error) error { return put("a.html", strings.NewReader(id)) })
		if err != nil {
			t.Fatal(err)
		}
		return m
	}
	id := pub("").ID
	place := func() string {
		m, err := s.Get(id)
		if err != nil {
			t.Fatal(err)
		}
		switch {
		case m.Done && m.Kept:
			return "two places"
		case m.Done:
			return "done"
		case m.Kept:
			return "kept"
		}
		return "inbox"
	}
	done := func(on bool) func() {
		return func() {
			m, _ := s.Get(id)
			if _, err := s.SetDone(id, m.Version, on); err != nil {
				t.Fatal(err)
			}
		}
	}
	keep := func(on bool) func() {
		return func() {
			if _, err := s.SetKept(id, on); err != nil {
				t.Fatal(err)
			}
		}
	}
	at := map[string]func(){"inbox": func() { done(false)(); keep(false)() }, "kept": keep(true), "done": done(true)}
	for _, c := range []struct {
		what string
		do   func()
		want map[string]string // from: to
	}{
		{"done", done(true), map[string]string{"inbox": "done", "kept": "done", "done": "done"}},
		{"not done", done(false), map[string]string{"inbox": "inbox", "kept": "kept", "done": "inbox"}},
		{"keep", keep(true), map[string]string{"inbox": "kept", "kept": "kept", "done": "kept"}},
		{"don't keep", keep(false), map[string]string{"inbox": "inbox", "kept": "inbox", "done": "done"}},
		{"a new version", func() { pub(id) }, map[string]string{"inbox": "inbox", "kept": "kept", "done": "inbox"}},
	} {
		for from, to := range c.want {
			at[from]()
			if c.do(); place() != to {
				t.Errorf("%s, from %s: %s, want %s", c.what, from, place(), to)
			}
		}
	}
	if m, _ := s.Get(id); !m.Unread() {
		t.Error("a new version of a kept one isn't unread")
	}
	// A meta.json that says both (edited by hand)
	keep(true)()
	f := filepath.Join(s.Dir(), id, "meta.json")
	b, _ := os.ReadFile(f)
	if err := os.WriteFile(f, bytes.Replace(b, []byte(`"kept"`), []byte(`"done":true,"kept"`), 1), 0o600); err != nil {
		t.Fatal(err)
	}
	if s, _ = NewStore(s.Dir()); place() != "kept" {
		t.Errorf("a file saying both: %s", place())
	}
}

// A backup's comment is held to what writing one is: a node or an edge, not both, and a short id
func TestCheckCommentsSpot(t *testing.T) {
	for name, c := range map[string]Comment{
		"both":     {Node: "n", Edge: "e"},
		"too long": {Node: strings.Repeat("a", commentMaxOn+1)},
		"not utf8": {Edge: "\xff"},
	} {
		c.ID, c.Version, c.Text = "0000000a", 1, "x"
		if err := checkComments(&Meta{Version: 1, Comments: []Comment{c}}); err == nil {
			t.Errorf("%s: kept", name)
		}
	}
	if err := checkComments(&Meta{Version: 1, Comments: []Comment{{ID: "0000000a", Version: 1, Text: "x", Node: "n"}}}); err != nil {
		t.Error(err)
	}
}

// A kept file is compared through, and not once the import is stopped
func TestSameAs(t *testing.T) {
	var b bytes.Buffer
	w := zip.NewWriter(&b)
	f, _ := w.Create("x")
	f.Write([]byte("same bytes"))
	w.Close()
	r, err := zip.NewReader(bytes.NewReader(b.Bytes()), int64(b.Len()))
	if err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(t.TempDir(), "x")
	os.WriteFile(p, []byte("same bytes"), 0o600)
	stopped, stop := context.WithCancel(context.Background())
	stop()
	if !sameAs(context.Background(), r.File[0], p) || sameAs(stopped, r.File[0], p) {
		t.Error("the same bytes: same, but not once stopped")
	}
}

// artitail -export leaves the data's disk room for the service writing to it; another disk may be filled
func TestExportToLeavesRoom(t *testing.T) {
	s := newTestStore(t)
	publish(t, s, "", map[string]string{"a.bin": strings.Repeat("x", 4096)})
	defer func(f func(string) (int64, bool), every int64) { FreeSpace, roomEvery = f, every }(FreeSpace, roomEvery)
	roomEvery = 1
	free := int64(exportSpare)
	FreeSpace = func(string) (int64, bool) { return free, true }
	out := t.TempDir()
	if err := ExportTo(s.dir, filepath.Join(out, "a.zip")); err != nil {
		t.Errorf("with room: %v", err)
	}
	free--
	if err := ExportTo(s.dir, filepath.Join(out, "b.zip")); !errors.Is(err, ErrDiskFull) {
		t.Errorf("without: %v", err)
	}
	if l, _ := os.ReadDir(out); len(l) != 1 {
		t.Errorf("%d files left", len(l))
	}
	if sameDisk(s.dir, "/dev") {
		t.Error("/dev taken for the data's disk")
	}
}

// Versions of more files than a version can have are refused before their names are compared (each with each of the
// version before, once: minutes for a crafted zip), and one whose reader left isn't sized
func TestImportManyFiles(t *testing.T) {
	names := make([]string, 0, 200_000)
	for i := range cap(names) {
		names = append(names, fmt.Sprintf("%x", i))
	}
	list, _ := json.Marshal(names)
	meta := fmt.Sprintf(`{"id":%q,"title":"t","entry":"0","version":2,"files":%s,"versions":[{"version":1,"entry":"0","files":%s},{"version":2,"entry":"0","files":%s}]}`, badID, list, list, list)
	z := buildZip(map[string]string{badID + "/meta.json": meta})
	s := newTestStore(t)
	start := time.Now()
	res, err := s.Import(bytes.NewReader(z), int64(len(z)), true)
	if err != nil || !strings.Contains(res.Failed[badID], "more than") || time.Since(start) > 5*time.Second {
		t.Errorf("%v %+v in %v", err, res, time.Since(start))
	}
}
