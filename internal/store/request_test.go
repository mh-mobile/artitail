package store

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

// A publish sent again with its request id gets the first one's result: no second version, the version it made
// (Made), with the artifact as it is now for the page and the app, as that version left it for an agent (v0.106's
// answer), only for the same device; with another artifact's id it's refused. Once
// its version is deleted, the page's or the app's (Seen) is told it's gone, an agent's publishes again. All of it
// after a restart too (a new Store on the same folder), and the ids aren't kept as sent.
func TestRequestIDReplays(t *testing.T) {
	s := newTestStore(t)
	sent := 0
	pub := func(id, req, node string, seen bool) (*Meta, error) {
		return s.Publish(&Meta{ID: id, RequestID: req, Creator: node, CreatedBy: "x", Seen: seen, UI: seen}, func(put func(string, io.Reader) error) error {
			sent++
			return put("index.html", strings.NewReader("x"))
		})
	}
	restart := func() {
		var err error
		if s, err = NewStore(s.Dir()); err != nil {
			t.Fatal(err)
		}
	}
	a, _ := pub("", "r1", "n1", false)
	if b, err := pub("", "r1", "n1", false); err != nil || b.ID != a.ID || b.Made != 1 || sent != 1 {
		t.Fatalf("new artifact again: %v %+v, sent %d", err, b, sent)
	}
	if b, _ := pub("", "r1", "n2", false); b.ID == a.ID { // another device's r1 is its own
		t.Errorf("another device's request replayed")
	}
	pub(a.ID, "r2", "n1", false)
	pub(a.ID, "", "n1", false) // v3
	restart()
	if b, err := pub(a.ID, "r2", "n1", false); err != nil || b.Made != 2 || b.Version != 2 || len(b.Versions) != 2 || sent != 4 {
		t.Errorf("v2 again: %v made v%d, v%d of %d, sent %d", err, b.Made, b.Version, len(b.Versions), sent)
	} else if m, _ := s.Get(a.ID); m.Version != 3 {
		t.Errorf("published again: v%d", m.Version)
	}
	if b, err := pub(a.ID, "r2", "n1", true); err != nil || b.Made != 2 || b.Version != 3 || len(b.Versions) != 3 {
		t.Errorf("v2 again from the page: %v made v%d, v%d of %d", err, b.Made, b.Version, len(b.Versions))
	}
	// from the page of someone not the owner (UI, not Seen): as it is now too, not an agent's answer
	if b, err := s.Publish(&Meta{ID: a.ID, RequestID: "r2", Creator: "n1", CreatedBy: "x", UI: true}, func(put func(string, io.Reader) error) error {
		return put("index.html", strings.NewReader("x"))
	}); err != nil || b.Made != 2 || b.Version != 3 || len(b.Versions) != 3 {
		t.Errorf("v2 again from another's page: %v made v%d, v%d of %d", err, b.Made, b.Version, len(b.Versions))
	}
	if _, err := pub("", "r2", "n1", false); !errors.Is(err, ErrRequestReused) {
		t.Errorf("r2 for a new artifact: %v", err)
	}
	if b, _ := os.ReadFile(filepath.Join(s.Dir(), a.ID, "meta.json")); strings.Contains(string(b), `"r2"`) || !strings.Contains(string(b), reqKey("n1", "r2")) {
		t.Errorf("meta.json: %s", b)
	}
	if _, err := s.DeleteVersion(a.ID, 2); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if _, err := pub(a.ID, "r2", "n1", true); !errors.Is(err, ErrGone) {
			t.Errorf("v2 deleted, again from the page: %v", err)
		}
		restart()
	}
	if b, err := pub(a.ID, "r2", "n1", false); err != nil || b.Made != 4 {
		t.Errorf("v2 deleted, again from an agent: %v %+v", err, b)
	}
	restart()
	if b, err := pub(a.ID, "r2", "n1", true); err != nil || b.Made != 4 || sent != 6 {
		t.Errorf("and again: %v %+v, sent %d", err, b, sent)
	}
	// In the trash: gone (after a restart too); put back, the first one's result again
	if err := s.Delete(a.ID, 4); err != nil {
		t.Fatal(err)
	}
	restart()
	if _, err := pub("", "r1", "n1", true); !errors.Is(err, ErrGone) {
		t.Errorf("in the trash, again: %v", err)
	}
	trash, _ := s.Trash()
	if _, err := s.Restore(trash[0].Key); err != nil {
		t.Fatal(err)
	}
	if b, err := pub("", "r1", "n1", true); err != nil || b.ID != a.ID || b.Made != 1 || b.Version != 4 {
		t.Errorf("put back, again: %v %+v", err, b)
	}
}

// A replay is answered only to a device that may still see the artifact: one tagged a bot since, sending again
// what it published on another's artifact, isn't told of it (its comments since), as a publish wouldn't tell it.
func TestRequestIDReplayAskedAgainAsBot(t *testing.T) {
	s := newTestStore(t)
	pub := func(id, req, node string, bot bool) (*Meta, error) {
		return s.Publish(&Meta{ID: id, RequestID: req, Creator: node, Bot: bot, CreatedBy: "x"}, func(put func(string, io.Reader) error) error {
			return put("index.html", strings.NewReader("x"))
		})
	}
	a, _ := pub("", "", "n2", false)
	if _, err := pub(a.ID, "r1", "n1", false); err != nil {
		t.Fatal(err)
	}
	if _, err := pub(a.ID, "r1", "n1", true); !errors.Is(err, ErrNotYours) {
		t.Errorf("a bot now, sent again: %v", err)
	}
	if b, err := pub(a.ID, "r1", "n1", false); err != nil || b.Version != 2 {
		t.Errorf("a person, sent again: %v %+v", err, b)
	}
}

// The same request sent twice at once: both pass the check before the files are read. The one whose add fails
// (a patch_artifact retry finds its edits already made in the version the first published) gets the first's
// answer, not its own error.
func TestRequestIDReplaysAfterAddFails(t *testing.T) {
	s := newTestStore(t)
	m, _ := s.Publish(&Meta{Creator: "n1", CreatedBy: "x"}, func(put func(string, io.Reader) error) error {
		return put("index.html", strings.NewReader("x"))
	})
	inA, inB, done := make(chan bool), make(chan bool), make(chan *Meta)
	go func() {
		a, _ := s.Publish(&Meta{ID: m.ID, RequestID: "r", Creator: "n1"}, func(put func(string, io.Reader) error) error {
			inA <- true
			<-inA
			return put("index.html", strings.NewReader("y"))
		})
		done <- a
	}()
	<-inA
	go func() {
		<-inB // B is past its first check; A publishes
		inA <- true
		<-done
		inB <- true
	}()
	b, err := s.Publish(&Meta{ID: m.ID, RequestID: "r", Creator: "n1"}, func(put func(string, io.Reader) error) error {
		inB <- true
		<-inB
		return errors.New("old not found")
	})
	if err != nil || b.Version != 2 {
		t.Errorf("the second: %v %+v", err, b)
	}
}

// Opening an artifact again writes nothing: only an unread latest is written, once.
func TestSetSeenWritesOnce(t *testing.T) {
	s := newTestStore(t)
	m, _ := s.Publish(&Meta{Creator: "n1", CreatedBy: "x"}, func(put func(string, io.Reader) error) error {
		return put("index.html", strings.NewReader("x"))
	})
	if !m.Unread() {
		t.Fatal("not unread")
	}
	meta := filepath.Join(s.Dir(), m.ID, "meta.json")
	os.Chtimes(meta, time.Time{}, time.Unix(1, 0))
	if s.SetSeen(m.ID, 2); stamp(t, meta) != 1 {
		t.Error("written for a version it hasn't")
	}
	if s.SetSeen(m.ID, 1); stamp(t, meta) == 1 {
		t.Error("not written")
	}
	os.Chtimes(meta, time.Time{}, time.Unix(1, 0))
	if s.SetSeen(m.ID, 1); stamp(t, meta) != 1 {
		t.Error("written again")
	}
	if m, _ := s.Get(m.ID); m.Unread() {
		t.Error("still unread")
	}
}

func stamp(t *testing.T, p string) int64 {
	st, err := os.Stat(p)
	if err != nil {
		t.Fatal(err)
	}
	return st.ModTime().Unix()
}

// v0106File is meta.json as v0.106 read it (metaFile, Meta, VersionInfo and Comment at v0.106.0, written out: one
// added since isn't in it): json.Unmarshal, which skips a field it doesn't know.
type v0106File struct {
	ID          string    `json:"id"`
	Title       string    `json:"title"`
	Description string    `json:"description,omitempty"`
	Tags        []string  `json:"tags,omitempty"`
	Project     string    `json:"project,omitempty"`
	Entry       string    `json:"entry"`
	Version     int       `json:"version"`
	Files       []string  `json:"files"`
	Created     time.Time `json:"created"`
	Updated     time.Time `json:"updated"`
	Versions    []struct {
		ChangeNote string    `json:"change_note,omitempty"`
		Version    int       `json:"version"`
		Entry      string    `json:"entry"`
		Files      []string  `json:"files"`
		Created    time.Time `json:"created"`
		CreatedBy  string    `json:"created_by,omitempty"`
		Bot        bool      `json:"bot,omitempty"`
	} `json:"versions"`
	CreatedBy   string `json:"created_by,omitempty"`
	LastVersion int    `json:"last_version,omitempty"`
	Comments    []struct {
		ID      string    `json:"id"`
		Version int       `json:"version"`
		At      *float64  `json:"at,omitempty"`
		Node    string    `json:"node,omitempty"`
		Edge    string    `json:"edge,omitempty"`
		Text    string    `json:"text"`
		Images  int       `json:"images,omitempty"`
		By      string    `json:"by"`
		Created time.Time `json:"created"`
		DoneIn  int       `json:"done_in,omitempty"`
	} `json:"comments,omitempty"`
	Related      []string `json:"related,omitempty"`
	Done         bool     `json:"done,omitempty"`
	OpenComments int      `json:"open_comments,omitempty"`
	Creator      string   `json:"creator_node,omitempty"`
	CreatorBot   bool     `json:"creator_bot,omitempty"`
	Unseen       int      `json:"unseen,omitempty"`
}

// jsonNames adds the JSON names of t's fields to out, and of theirs (versions.entry), as encoding/json writes them.
func jsonNames(t reflect.Type, pre string, out map[string]bool) {
	for t.Kind() == reflect.Pointer || t.Kind() == reflect.Slice {
		t = t.Elem()
	}
	if t.Kind() != reflect.Struct || t == reflect.TypeFor[time.Time]() {
		return
	}
	for i := range t.NumField() {
		f := t.Field(i)
		name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
		if f.Anonymous && name == "" {
			jsonNames(f.Type, pre, out)
		} else if f.IsExported() && name != "-" {
			out[pre+cmp.Or(name, f.Name)] = true
			jsonNames(f.Type, pre+cmp.Or(name, f.Name)+".", out)
		}
	}
}

// Rolled back to v0.106, a meta.json written now reads as it was: the request ids, who marked a comment
// done and what is kept (in the inbox again there) are its only new fields, and only meta.json has the ids (not a backup, nor Meta as the API and MCP send it). Written by v0.106 again, it reads
// here, its ids gone.
func TestMetaRollsBack(t *testing.T) {
	s := newTestStore(t)
	m, err := s.Publish(&Meta{RequestID: "r1", RequestSum: "s", Creator: "n1", CreatedBy: "x"}, func(put func(string, io.Reader) error) error {
		return put("index.html", strings.NewReader("x"))
	})
	if err != nil {
		t.Fatal(err)
	}
	if m, err = s.AddComment(m.ID, "", 1, Spot{}, "c", "me"); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(filepath.Join(s.Dir(), m.ID, "meta.json"))
	var f v0106File
	if err := json.Unmarshal(b, &f); err != nil || f.ID != m.ID || len(f.Versions) != 1 || len(f.Comments) != 1 || f.Creator != "n1" || f.Unseen != 1 {
		t.Fatalf("v0.106 reads %v %+v", err, f)
	}
	now, old := map[string]bool{}, map[string]bool{}
	jsonNames(reflect.TypeFor[metaFile](), "", now)
	jsonNames(reflect.TypeFor[v0106File](), "", old)
	for key := range now {
		if !old[key] && key != "requests" && key != "comments.by_hand" && key != "kept" && !strings.HasPrefix(key, "requests.") {
			t.Errorf("v0.106 doesn't know %q", key)
		}
	}
	k, _ := json.Marshal(f)
	var zip bytes.Buffer
	if _, err := s.Export(&zip); err != nil {
		t.Fatal(err)
	}
	api, _ := json.Marshal(m)
	for _, out := range []string{zip.String(), string(api)} {
		if strings.Contains(out, reqKey("n1", "r1")) || strings.Contains(out, `"requests"`) {
			t.Error("the request id is sent")
		}
	}
	if err := os.WriteFile(filepath.Join(s.Dir(), m.ID, "meta.json"), k, 0o600); err != nil { // v0.106 writes it again
		t.Fatal(err)
	}
	s, _ = NewStore(s.Dir())
	if m, err := s.Get(m.ID); err != nil || len(m.Comments) != 1 || m.Creator != "n1" || len(m.requests) != 0 {
		t.Errorf("read back: %v %+v", err, m)
	}
}

// A key whose version was deleted, sent again by an agent, made another artifact: after a restart its retry gets
// that one, whichever folder is read first (ids are random: tried a few times).
func TestRequestIDRepublishedElsewhere(t *testing.T) {
	for range 8 {
		s := newTestStore(t)
		pub := func(id string) *Meta {
			m, err := s.Publish(&Meta{ID: id, RequestID: map[bool]string{true: "r1"}[id == ""], Creator: "n1", CreatedBy: "x"}, func(put func(string, io.Reader) error) error {
				return put("index.html", strings.NewReader("x"))
			})
			if err != nil {
				t.Fatal(err)
			}
			return m
		}
		a := pub("")
		pub(a.ID)
		if _, err := s.DeleteVersion(a.ID, 1); err != nil {
			t.Fatal(err)
		}
		b := pub("") // r1 again: its v1 gone, published again
		s, _ = NewStore(s.Dir())
		if c := pub(""); b.ID == a.ID || c.ID != b.ID {
			t.Fatalf("a %s, b %s, then %s", a.ID, b.ID, c.ID)
		}
	}
}

// A meta that can't be read now isn't taken for one deleted: the retry is refused with the error (tried again, it
// is answered), never published again (an agent's) nor told it's gone (the page's); a picture of a comment sent
// again the same way isn't taken for other contents.
func TestReplayReadError(t *testing.T) {
	s := newTestStore(t)
	pub := func(seen bool) (*Meta, error) {
		return s.Publish(&Meta{RequestID: "r1", Creator: "n1", CreatedBy: "x", Seen: seen, UI: seen}, func(put func(string, io.Reader) error) error {
			return put("index.html", strings.NewReader("x"))
		})
	}
	a, _ := pub(false)
	pic := jpegOf(2, 2)
	if _, err := s.AddComment(a.ID, "0000000a", 1, Spot{}, "c", "me", pic); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{filepath.Join(s.dir, a.ID, commentDir, commentImageName("0000000a", 1)), filepath.Join(s.dir, a.ID, "meta.json")} {
		os.Chmod(f, 0)
		defer os.Chmod(f, 0o600)
	}
	for _, seen := range []bool{false, true} {
		if m, err := pub(seen); err == nil || errors.Is(err, ErrGone) || errors.Is(err, ErrNotFound) {
			t.Errorf("seen %v: %v %+v", seen, err, m)
		}
	}
	os.Chmod(filepath.Join(s.dir, a.ID, "meta.json"), 0o600)
	if _, err := s.AddComment(a.ID, "0000000a", 1, Spot{}, "c", "me", pic); err == nil || errors.Is(err, ErrCommentID) || errors.Is(err, ErrNotFound) {
		t.Errorf("comment again: %v", err)
	}
	if l, _ := s.List("", "", ""); len(l) != 1 {
		t.Errorf("%d artifacts", len(l))
	}
}

// An agent's request id is answered reqKeep, the page's and the app's while their version is listed, then reqKeep
// from its deletion; one written without a time counts from when it is read. Those no longer answered leave
// meta.json with the next publish, and the requests count in its size.
func TestRequestIDsExpire(t *testing.T) {
	defer func(d time.Duration, n int) { reqKeep, metaMax = d, n }(reqKeep, metaMax)
	s := newTestStore(t)
	pub := func(id, req string, seen bool) (*Meta, error) {
		return s.Publish(&Meta{ID: id, RequestID: req, Creator: "n1", CreatedBy: "x", Seen: seen, UI: seen}, func(put func(string, io.Reader) error) error {
			return put("index.html", strings.NewReader(req))
		})
	}
	restart := func() {
		var err error
		if s, err = NewStore(s.Dir()); err != nil {
			t.Fatal(err)
		}
	}
	a, _ := pub("", "", false)
	name := filepath.Join(s.Dir(), a.ID, "meta.json")
	for _, c := range []struct {
		req  string
		seen bool
	}{{"agent", false}, {"page", true}, {"deleted", true}, {"no time", false}, {"old", false}} { // v2 to v6
		pub(a.ID, c.req, c.seen)
	}
	// Made a month ago; one written before requests had a time
	b, _ := os.ReadFile(name)
	f := metaFile{Meta: &Meta{}}
	json.Unmarshal(b, &f)
	for i, r := range f.Requests {
		f.Requests[i].At = time.Now().Add(-30 * 24 * time.Hour)
		if r.Key == reqKey("n1", "no time") {
			f.Requests[i].At = time.Time{}
		}
	}
	b, _ = json.Marshal(f)
	os.WriteFile(name, b, 0o600)
	restart()
	if _, err := s.DeleteVersion(a.ID, 4); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		req  string
		seen bool
		made int
		err  error
	}{
		{"agent", false, 7, nil},      // a month: published again
		{"page", true, 3, nil},        // listed
		{"deleted", true, 0, ErrGone}, // deleted now
		{"no time", false, 5, nil},    // from now
	} {
		if m, err := pub(a.ID, c.req, c.seen); !errors.Is(err, c.err) || c.err == nil && m.Made != c.made {
			t.Errorf("%s: %v %+v", c.req, err, m)
		}
	}
	if b, _ := os.ReadFile(name); strings.Contains(string(b), reqKey("n1", "old")) {
		t.Errorf("an agent's month-old request kept")
	}
	// A week later, the agent's is gone (before a restart too), and the page's whose version was deleted
	reqKeep = 0
	if m, _ := pub(a.ID, "no time", false); m.Made != 8 {
		t.Errorf("an agent's, a week after: %+v", m)
	}
	restart()
	if m, _ := pub(a.ID, "deleted", true); m.Made != 9 {
		t.Errorf("deleted, a week after: %+v", m)
	}
	if m, _ := pub(a.ID, "page", true); m.Made != 3 {
		t.Errorf("listed, a week after: %+v", m)
	}
	m, _ := s.Get(a.ID)
	b, _ = json.Marshal(m)
	metaMax = len(b) + 100
	if err := checkMeta(m); !errors.Is(err, ErrMetaSize) {
		t.Errorf("requests not counted: %v", err)
	}
}

// Put back from the trash, an artifact leaves its request ids an agent's retry took to another artifact since (its
// version deleted, published again there) to that one: after a restart, whichever folder is read first, the key
// answers the other. The other gone too, the key is its again.
func TestRestoreLeavesKeysTakenSince(t *testing.T) {
	s := newTestStore(t)
	pub := func() *Meta {
		m, err := s.Publish(&Meta{RequestID: "r1", Creator: "n1", CreatedBy: "x"}, func(put func(string, io.Reader) error) error {
			return put("index.html", strings.NewReader("x"))
		})
		if err != nil {
			t.Fatal(err)
		}
		return m
	}
	a := pub()
	if err := s.Delete(a.ID, 1); err != nil {
		t.Fatal(err)
	}
	b := pub()
	trash, _ := s.Trash()
	if _, err := s.Restore(trash[0].Key); err != nil {
		t.Fatal(err)
	}
	if m, _ := readMeta(filepath.Join(s.dir, a.ID)); b.ID == a.ID || len(m.requests) != 0 {
		t.Errorf("a %s b %s: a keeps %+v", a.ID, b.ID, m.requests)
	}
	s, _ = NewStore(s.Dir())
	if c := pub(); c.ID != b.ID {
		t.Errorf("answered %s, not %s", c.ID, b.ID)
	}
	// That one deleted too: the key is the one put back's again
	s = newTestStore(t)
	a = pub()
	s.Delete(a.ID, 1)
	s.Delete(pub().ID, 1)
	trash, _ = s.Trash()
	if _, err := s.Restore(trash[slices.IndexFunc(trash, func(x Trashed) bool { return x.ID == a.ID })].Key); err != nil {
		t.Fatal(err)
	}
	if c := pub(); c.ID != a.ID {
		t.Errorf("answered %s, not %s", c.ID, a.ID)
	}
}

// A comment's pictures go only while no comment of its id is listed: a delete's (or a failed add's) cleanup comes
// after the write, and a retry of the comment may have put them back meanwhile.
func TestCommentPicturesLateCleanup(t *testing.T) {
	s := newTestStore(t)
	id := publish(t, s, "", map[string]string{"a.html": "x"}).ID
	pic := jpegOf(2, 2)
	if _, err := s.AddComment(id, "0000000a", 1, Spot{}, "c", "me", pic); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DeleteComment(id, "0000000a"); err != nil {
		t.Fatal(err)
	}
	m, err := s.AddComment(id, "0000000a", 1, Spot{}, "c", "me", pic) // sent again: its answer was lost
	if err != nil {
		t.Fatal(err)
	}
	s.removeCommentImages(id, "0000000a", 1) // the delete's, late
	if b, err := s.CommentImage(m, "0000000a", 1); err != nil || !bytes.Equal(b, pic) {
		t.Errorf("the picture: %v", err)
	}
}

// An artifact deleted: the page's and the app's keys are told it's gone reqKeep from then (after a restart too);
// put back, they're answered again. An agent's keeps its own time: a month old, it isn't brought back with it.
func TestRequestIDsOfOneDeleted(t *testing.T) {
	s := newTestStore(t)
	pub := func(id, req string, seen bool) (*Meta, error) {
		return s.Publish(&Meta{ID: id, RequestID: req, Creator: "n1", CreatedBy: "x", Seen: seen, UI: seen}, func(put func(string, io.Reader) error) error {
			return put("index.html", strings.NewReader(req))
		})
	}
	restart := func() {
		var err error
		if s, err = NewStore(s.Dir()); err != nil {
			t.Fatal(err)
		}
	}
	a, _ := pub("", "", false)
	pub(a.ID, "agent", false) // v2
	pub(a.ID, "page", true)   // v3
	name := filepath.Join(s.Dir(), a.ID, "meta.json")
	b, _ := os.ReadFile(name)
	f := metaFile{Meta: &Meta{}}
	json.Unmarshal(b, &f)
	for i := range f.Requests {
		f.Requests[i].At = time.Now().Add(-30 * 24 * time.Hour)
	}
	b, _ = json.Marshal(f)
	os.WriteFile(name, b, 0o600)
	restart()
	if err := s.Delete(a.ID, 3); err != nil {
		t.Fatal(err)
	}
	restart()
	if _, err := pub(a.ID, "page", true); !errors.Is(err, ErrGone) {
		t.Errorf("the page's, deleted: %v", err)
	}
	trash, _ := s.Trash()
	if _, err := s.Restore(trash[0].Key); err != nil {
		t.Fatal(err)
	}
	if m, err := pub(a.ID, "agent", false); err != nil || m.Made != 4 {
		t.Errorf("the agent's, put back: %v %+v", err, m)
	}
	if m, err := pub(a.ID, "page", true); err != nil || m.Made != 3 {
		t.Errorf("the page's, put back: %v %+v", err, m)
	}
}
