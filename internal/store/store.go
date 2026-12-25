package store

import (
	"cmp"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

// Meta is one artifact. Files live in <data>/<id>/v<Version>/.
// Entry/Files/Version describe the latest version; Versions lists all of them.
type Meta struct {
	// ChangeNote belongs only to the new version, never inherited from a previous publish.
	ChangeNote  string        `json:"-"`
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
	// A deleted artifact's is kept in <data>/.deleted/<id>, for a backup of it restored later (and after it
	// left the trash).
	LastVersion int       `json:"last_version,omitempty"`
	Comments    []Comment `json:"comments,omitempty"` // comments.go
	// Related: ids of other artifacts about the same thing (a video and the page it explains). The page shows
	// them both ways; an id deleted since is skipped where shown
	Related []string `json:"related,omitempty"`
	// Done: the owner has finished with it. Off their list until a new version, which clears it (SetDone)
	Done bool `json:"done,omitempty"`
	// Kept: the owner keeps it to come back to (ストック): off their inbox, and a new version stays there, unread. Never
	// with Done (SetKept, SetDone): an artifact is in one place
	Kept bool `json:"kept,omitempty"`
	// Resolves: ids of comments a new version addresses (set by an owner's publish; never stored)
	Resolves []string `json:"-"`
	// OpenComments counts the open comments, in what MCP's list_artifacts returns (instead of them)
	OpenComments int `json:"open_comments,omitempty"`
	// Creator: the stable id (WhoIs) of the device that made it, so a bot is held to its own. Kept in meta.json
	// (metaFile), never in a response or a backup. In a publish: the device publishing.
	Creator string `json:"-"`
	// CreatorBot: the device that made it is a bot (its first version's, kept when that version is deleted). Kept
	// in meta.json (metaFile) only
	CreatorBot bool `json:"-"`
	// Bot: a publish from a bot (a tagged device): a new version only of what it made; never stored
	Bot bool `json:"-"`
	// KeepFiles: a new version also keeps the files of the previous one it isn't sent (MCP keep_files); never stored
	KeepFiles bool `json:"-"`
	// BaseVersion: the version a new version was made from (MCP base_version); a newer latest refuses it
	// (ErrBehind), so two agents editing at once don't silently drop each other's change. 0: not checked
	BaseVersion int `json:"-"`
	// Over: the owner's board saved over the versions after this one, up to BaseVersion (from the page or the app):
	// what they addressed isn't in it, so their comments are open again, in the same write. It is the newest
	// version whose comments the board keeps as they are: the one it was made from, or the page it was restored
	// over (the page's draft.top). 0: none. Never stored
	Over int `json:"-"`
	// RequestID: the caller's id for this publish (MCP request_id, HTTP Idempotency-Key); the same again, from
	// the same device, gets the first one's result (a retry after a lost answer), after a restart too. Stored only
	// hashed with the device, in requests
	RequestID string `json:"-"`
	// RequestSum: a hash of what the request sends: the same id with other contents is another publish, not a retry
	RequestSum string `json:"-"`
	// Made: in what Publish returns, the version it made. A retry's (RequestID) is the first one's, and the
	// latest (Version) may be newer since. Never stored
	Made int `json:"-"`
	// requests: the publishes of its versions that named a request id. Kept in meta.json (metaFile) only, and after
	// their version is deleted: a retry from the page or the app is told it's gone (ErrGone)
	requests []request
	// IDLater: ID comes with the files (HTTP's multipart), so a request id is matched only once they are read
	IDLater bool `json:"-"`
	// Unseen: the first version published that the owner hasn't seen; unread while the latest is it or newer
	// (Unread: numbers aren't reused). Kept in meta.json (metaFile) only: what the owner has looked at is theirs, not in a response
	// (the server adds unread for the owner) or a backup
	Unseen int `json:"-"`
	// Seen: a publish the owner made from the page or the app: not unread for them, and a retry of one whose
	// version was deleted since isn't published again (ErrGone). Never stored
	Seen bool `json:"-"`
	// UI: a publish from the page or the app, the owner's or not (replayed). Never stored
	UI bool `json:"-"`
}

// request is a publish that named a request id, as meta.json keeps it.
type request struct {
	Key  string    `json:"key"`            // reqKey: the device's and its id's hash (an id is any string, which JSON may not keep as it is)
	Sum  string    `json:"sum"`            // its RequestSum
	V    int       `json:"v"`              // the version it made; 1: it made the artifact
	At   time.Time `json:"at"`             // when it was made, or its version deleted (unlisted)
	Mine bool      `json:"mine,omitempty"` // the owner's, from the page or the app (Seen)
}

// reqKeep: how long a request id is answered (live)
var reqKeep = 7 * 24 * time.Hour

// live: a retry of it still gets its result. An agent's for reqKeep: it retries within minutes. The page's and the
// app's while its version is listed (a draft may wait days for the network), then reqKeep, to be told it's gone.
func (r request) live(listed bool) bool { return r.Mine && listed || time.Since(r.At) < reqKeep }

func reqKey(node, id string) string {
	h := sha256.Sum256([]byte(node + "\x00" + id))
	return hex.EncodeToString(h[:])
}

// Unread: the latest version hasn't been seen by the owner. One they looked at stays read when the newer ones
// are deleted (they all come after Unseen).
func (m *Meta) Unread() bool { return m.Unseen != 0 && m.Unseen <= m.Version }

// metaFile is a meta as meta.json holds it: with its creator, which Meta leaves out of everything sent.
type metaFile struct {
	*Meta
	Creator    string    `json:"creator_node,omitempty"`
	CreatorBot bool      `json:"creator_bot,omitempty"`
	Unseen     int       `json:"unseen,omitempty"`
	Requests   []request `json:"requests,omitempty"`
}

func fileOf(m *Meta) metaFile { return metaFile{m, m.Creator, m.CreatorBot, m.Unseen, m.requests} }

// writeMeta writes m as the meta of artifact id (its folder's name: a copied folder's meta holds another).
func (s *Store) writeMeta(id string, m *Meta) error {
	return writeJSONAtomic(filepath.Join(s.dir, id, "meta.json"), fileOf(m))
}

// BotMay says whether a caller (node: its device's stable id) may touch m: anyone but a bot may, a bot only
// what it made. An artifact from before creators were kept has none: no bot's.
func BotMay(m *Meta, node string, bot bool) bool { return !bot || node != "" && node == m.Creator }

// Device is who asks for a change: a bot only changes what it made (BotMay). The zero value is a person.
type Device struct {
	Node string
	Bot  bool
}

func (d Device) may(m *Meta) bool { return BotMay(m, d.Node, d.Bot) }

// ForBot leaves out of m what a bot isn't told: the names of the people's devices that published its later
// versions or wrote its comments. m is the caller's copy (Store.get reads it afresh).
func ForBot(m *Meta, bot bool) *Meta {
	if !bot {
		return m
	}
	for i := range m.Versions {
		if !m.Versions[i].Bot {
			m.Versions[i].CreatedBy = ""
		}
	}
	if v, ok := m.At(0); !ok || !v.Bot {
		m.CreatedBy = ""
	}
	for i := range m.Comments { // a bot writes none
		m.Comments[i].By = ""
	}
	return m
}

// BotsView is list as a caller sees it: a bot, only what it made, as ForBot leaves it.
func BotsView(list []*Meta, node string, bot bool) []*Meta {
	list = slices.DeleteFunc(list, func(m *Meta) bool { return !BotMay(m, node, bot) })
	for _, m := range list {
		ForBot(m, bot)
	}
	return list
}

// botQuota is the most a bot's artifacts take on the disk, every version counted: past it, it publishes
// nothing more until some are deleted. The publish that crosses it still lands (at most server's botUploadMax over).
var botQuota int64 = 4 << 30

var ErrBotFull = Words{"このボットの成果物が上限（4 GB）に達しました。いくつか削除するまで、このボットは公開できません", "This bot's artifacts have reached their limit (4 GB): it can't publish until some are deleted"}

// usedBy sums the size on disk of the artifacts node made: a file kept into later versions (keep_files, a
// hard link) once, as it takes the room once.
func (s *Store) usedBy(node string) int64 {
	ents, _ := os.ReadDir(s.dir)
	var n int64
	seen := map[[2]uint64]bool{}
	for _, e := range ents {
		if m, err := s.get(e.Name()); err != nil || m.Creator != node {
			continue
		}
		n += sizeOf(filepath.Join(s.dir, e.Name()), seen, commentDir) // the owner's pictures, not the bot's
	}
	return n
}

// sizeOf sums what the files under dir take, each (by device and inode) once in seen; skip: a folder in dir left out.
func sizeOf(dir string, seen map[[2]uint64]bool, skip string) (n int64) {
	filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if skip != "" && p == filepath.Join(dir, skip) {
				return filepath.SkipDir
			}
			return nil
		}
		if i, err := d.Info(); err == nil {
			if st, ok := i.Sys().(*syscall.Stat_t); ok {
				k := [2]uint64{uint64(st.Dev), st.Ino}
				if seen[k] {
					return nil
				}
				seen[k] = true
			}
			n += i.Size()
		}
		return nil
	})
	return n
}

// ErrNotYours is what a bot is told of an artifact it didn't make: not found, as of one that doesn't exist, so
// it can't tell which ids are in use. Logged as a refusal (refused).
var ErrNotYours = notYours{}

type notYours struct{}

func (notYours) Error() string        { return ErrNotFound.Error() }
func (notYours) Is(target error) bool { return target == ErrNotFound }

type VersionInfo struct {
	ChangeNote string    `json:"change_note,omitempty"`
	Version    int       `json:"version"`
	Entry      string    `json:"entry"`
	Files      []string  `json:"files"`
	Created    time.Time `json:"created"`
	CreatedBy  string    `json:"created_by,omitempty"` // tailnet device that published it
	Bot        bool      `json:"bot,omitempty"`        // published by a bot: its device name is whatever the bot calls itself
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
	Deleted func(id string, v int) error
	// Published hears of each version published (v 1: a new artifact), with the device that published it; not of
	// a retry answered again. Called under the lock: it must not block or call the Store. nil: nothing to tell.
	Published func(id string, v int, by string)
	// reqs: the publishes done with a RequestID, by reqKey: the metas' requests, read at the start (sweep). Under mu.
	// ponytail: one of an artifact purged from the trash is forgotten at the next start, and published again then
	reqs map[string]reqDone
}

type reqDone struct {
	request
	asked, id string // the id the publish named ("": a new artifact), and the artifact it made a version of
}

// remember adds m's live requests to the index, at the start (sweep) and as it is put back (Restore). One whose
// version was deleted doesn't take the place of another artifact's: an agent's retry of it made that one since.
func (s *Store) remember(m *Meta) {
	for _, r := range m.requests {
		d := reqDone{r, "", m.ID}
		if r.V != 1 { // a new artifact's version is 1, and only its
			d.asked = m.ID
		}
		if _, listed := m.At(r.V); r.live(listed) && (listed || s.reqs[r.Key].id == "") {
			s.reqs[r.Key] = d
		}
	}
}

// unlisted: m's requests of version v (0: all of them) are of one deleted now: the page's and the app's live
// reqKeep from now on (an agent's keeps its time); in m, which the caller writes, and in the index. Under s.mu.
func (s *Store) unlisted(m *Meta, v int) {
	for i, r := range m.requests {
		if r.Mine && (v == 0 || r.V == v) {
			m.requests[i].At = time.Now()
			if d := s.reqs[r.Key]; d.id == m.ID {
				d.At = m.requests[i].At
				s.reqs[r.Key] = d
			}
		}
	}
}

// Known: this device's key is of a publish whose version is there, so sent again it writes nothing (an upload's
// check of the free space before it reads the files passes it).
func (s *Store) Known(node, key string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	d, ok := s.reqs[reqKey(node, key)]
	if !ok || !d.live(d.Mine) {
		return false
	}
	m, err := s.get(d.id)
	if err != nil {
		return false
	}
	_, listed := m.At(d.V)
	return listed
}

// ErrOverOwner: only the owner's page or app saves a board over others' versions (Over).
var ErrOverOwner = Words{"over は、持ち主が ArtiTail のページかアプリから送るものです", "over is the owner's, from the ArtiTail page or app"}

// ErrGone: a retry from the page or the app of a publish whose version was deleted since (agents publish again).
var ErrGone = Words{"この送信で公開した版は、その後に削除されています。もう一度は公開していません。公開し直すなら、新しく送ってください", "What this request published was deleted since, so it wasn't published again. To publish it again, send it as a new request"}

// ErrRequestReused: a request id sent again with another artifact's id (or a new one's), or other contents.
var ErrRequestReused = Words{"前の公開に使った番号（request_id、HTTP では Idempotency-Key）で、違う中身が送られました。公開していません。もう一度送ってください（番号は公開ごとに変えます）", "request_id (Idempotency-Key over HTTP) was used for another publish: send a new one for each publish"}

// errLater: a request id known, sent with an id and contents not known yet (HTTP's are in its body): decided then.
var errLater = errors.New("later")

// replayed is the result of the publish in.RequestID named before, if it was done (ok); under s.mu.
// early: before the files are read, when in.ID may not be known yet (errLater).
func (s *Store) replayed(in *Meta, early bool) (m *Meta, ok bool, err error) {
	if in.RequestID == "" {
		return nil, false, nil
	}
	if len(in.RequestID) > 200 {
		return nil, true, Words{"request_id（HTTP では Idempotency-Key）が長すぎます（200 バイトまで）", "request_id (Idempotency-Key over HTTP) is too long (200 bytes at most)"}
	}
	d, done := s.reqs[reqKey(in.Creator, in.RequestID)]
	if !done || !d.live(d.Mine) { // the page's and the app's: whether its version is listed is looked at below
		return nil, false, nil
	}
	if early && (in.IDLater || d.asked != in.ID) {
		return nil, false, errLater
	}
	if d.asked != in.ID {
		return nil, true, ErrRequestReused
	}
	m, err = s.get(d.id)
	if pe := (*fs.PathError)(nil); err != nil && !errors.Is(err, ErrNotFound) { // there, maybe: can't tell now (the server's error, 500)
		if !errors.As(err, &pe) { // a meta.json not JSON: not the client's either
			err = &fs.PathError{Op: "read", Path: d.id + "/meta.json", Err: err}
		}
		return nil, true, err
	}
	if err == nil && !BotMay(m, in.Creator, in.Bot) { // a bot now (tagged since, or its artifact restored as no one's): not told of it
		return nil, true, ErrNotYours
	}
	i := -1
	if err == nil {
		i = slices.IndexFunc(m.Versions, func(x VersionInfo) bool { return x.Version == d.V })
	}
	if i < 0 { // deleted since
		if in.Seen && d.live(false) { // the owner's page or app: it was there, and they (or another of theirs) took it away
			return nil, true, ErrGone
		}
		return nil, false, nil // an agent's: published again
	}
	if d.Sum != in.RequestSum { // answered with the first one's, this one would be lost and said to be published
		return nil, true, fmt.Errorf("%w. Nothing was published now: that one made %s v%d with other contents", ErrRequestReused, d.id, d.V)
	}
	// What the publish answers (dropped, resolved) is read from the version it made, and the one before. The page and
	// the app (anyone's) get the artifact as it is now (their latest never goes back); an agent as that version left
	// it, as v0.106 answered: artifact.version is the one it made, which it may publish from (base_version)
	m.Made = d.V
	if !in.UI {
		v := m.Versions[i]
		m.Versions, m.Version, m.Entry, m.Files, m.CreatedBy, m.Updated = m.Versions[:i+1], v.Version, v.Entry, v.Files, v.CreatedBy, v.Created
	}
	return m, true, nil
}

// asked records in.RequestID's result on m, for a retry of it; written with the version, then remembered (done).
// The requests no longer live go then.
func asked(in, m *Meta) {
	if in.RequestID == "" {
		return
	}
	k := reqKey(in.Creator, in.RequestID)
	m.requests = append(slices.DeleteFunc(m.requests, func(r request) bool {
		_, listed := m.At(r.V)
		return r.Key == k || !r.live(listed)
	}), request{k, in.RequestSum, m.Version, time.Now(), in.Seen})
}

// done: m, with in.RequestID's version, is written: a retry gets its result; under s.mu. The agents' no longer
// live go (the page's and the app's at the next start).
func (s *Store) done(in, m *Meta) {
	if in.RequestID == "" {
		return
	}
	for k, d := range s.reqs {
		if !d.live(d.Mine) {
			delete(s.reqs, k)
		}
	}
	s.reqs[reqKey(in.Creator, in.RequestID)] = reqDone{m.requests[len(m.requests)-1], in.ID, m.ID}
}

// Dir is the data folder.
func (s *Store) Dir() string { return s.dir }

var ErrNotFound = errors.New("not found")

// Words is a text for a person, in the page's two languages. As an error it says the English (agents, logs);
// the server picks the request's (JaText: the Japanese).
type Words struct{ Ja, En string }

func (m Words) Error() string  { return m.En }
func (m Words) JaText() string { return m.Ja }

// ErrWhoIs is the answer while the tailnet can't say which device asks (botOf: no node). It would count as a
// bot, and a person would get an empty list, a bot's quota and their uploads marked as a bot's: ask again.
var ErrWhoIs = Words{"この端末を確かめられませんでした（tailnet から応答がありません）。少し待ってから、もう一度試してください", "Couldn't tell which device this is (no answer from the tailnet): try again in a moment"}

// Errors a person can cause from the page; the server says them in Japanese (jaErrs), agents get these.
var (
	ErrNoFiles     = errors.New("no files")
	ErrNoTitle     = errors.New("title can't be empty")
	ErrBadProject  = errors.New("invalid project name")
	ErrMetaText    = fmt.Errorf("title, description and tags are too long (%d KB together at most)", MetaMaxText>>10)
	ErrMetaSize    = errors.New("too many versions and files: delete old versions first")
	ErrOnlyVersion = errors.New("it is the only version: delete the artifact instead")
)

// ErrBehind: a new version was made from another than the latest (BaseVersion); nothing was published.
var ErrBehind = Words{"base_version が最新の版ではありません（その後に版が公開されたか、削除されました）。公開していません。読み直して（get_artifact）変更を取り込み、その版を base_version にして公開してください", "base_version is not the latest version (one was published or deleted since): nothing was published. Read it again (get_artifact), merge your change into it, and publish with its version as base_version"}

// MaxRelated: at most this many related artifacts.
const MaxRelated = 20

// related checks ids for the artifact self (under s.mu): ones d may touch, not self, each once; nil for none.
// An id unknown and a bot's not its own are refused alike: a bot doesn't learn what else exists. by made self:
// a bot's artifact names only that bot's (it reads its related ids), whoever links them.
func (s *Store) related(self string, ids []string, d, by Device) ([]string, error) {
	out := []string{}
	for _, id := range ids {
		if id = strings.TrimSpace(id); id == "" || id == self || slices.Contains(out, id) {
			continue
		}
		if m, err := s.get(id); err != nil || !d.may(m) || !by.may(m) {
			return nil, fmt.Errorf("related: no artifact with id %q", id)
		}
		out = append(out, id)
	}
	if len(out) > MaxRelated {
		return nil, fmt.Errorf("related: %d artifacts at most", MaxRelated)
	}
	if len(out) == 0 {
		return nil, nil
	}
	return out, nil
}

// ErrStale: the latest isn't the one the request names: published since, or that one deleted (nothing was changed).
var ErrStale = Words{"最新の版が変わっていたので（新しい版が出たか、削除されました）、削除していません", "The latest version has changed (one was published or deleted meanwhile): nothing was deleted"}

func NewStore(dir string) (*Store, error) {
	dir = filepath.Clean(dir) // error paths are clean; redacting them (import) compares against this
	// Leftovers from a crash mid-upload or mid-thumbnail go; the folder stays: on a full disk it couldn't be made
	// again, and the service wouldn't start to delete anything
	tmp := filepath.Join(dir, ".tmp")
	if err := os.MkdirAll(tmp, 0o700); err != nil {
		return nil, err
	}
	s := &Store{dir: dir, reqs: map[string]reqDone{}}
	s.sweep() // before .tmp is emptied: it says which publishes a crash cut off (placing)
	ents, _ := os.ReadDir(tmp)
	for _, e := range ents {
		os.RemoveAll(filepath.Join(tmp, e.Name()))
	}
	return s, nil
}

// sweep removes the version folders and thumbnails of versions no meta lists: a publish that crashed before its
// meta was written, or a deleted version whose files couldn't be removed. Numbers are never reused, so none of
// them can become listed. A version newer than any the meta knows is kept, set aside (asideNewer). An artifact whose
// meta can't be read, or is another's (a copy of its folder), is left alone, and so is any name the store doesn't
// make (v2.bak).
// An artifact's folder without meta is removed if empty (a first publish that crashed used to leave one);
// one that holds anything is left for a person to look at, and said so.
// It reads the publishes' request ids (remember): the trash's first (a retry of one is told it's gone), then the
// list's, which win.
func (s *Store) sweep() {
	trash, _ := os.ReadDir(filepath.Join(s.dir, ".trash"))
	for _, e := range trash {
		if id, _, ok := trashKey(e.Name()); ok {
			if m, err := readMeta(filepath.Join(s.dir, ".trash", e.Name())); err == nil && m.ID == id {
				s.remember(m)
			}
		}
	}
	ents, _ := os.ReadDir(s.dir)
	for _, e := range ents {
		m, err := s.get(e.Name())
		if errors.Is(err, ErrNotFound) && validID(e.Name()) && e.IsDir() {
			if os.Remove(filepath.Join(s.dir, e.Name())) != nil { // only an empty folder
				log.Printf("start: %s has files but no meta.json: not listed, and backups fail until it is moved out of the data folder", e.Name())
			}
			continue
		}
		if err != nil {
			continue
		}
		s.remember(m)
		if err := s.asideNewer(filepath.Join(s.dir, m.ID), m); err != nil {
			log.Printf("start: %s: %q", m.ID, err)
			continue
		}
		files, _ := os.ReadDir(filepath.Join(s.dir, m.ID))
		aside := false
		for _, f := range files {
			aside = aside || strings.Contains(f.Name(), asideExt)
			if n, old := versionOf(f.Name()); n > 0 {
				if _, listed := m.At(n); old || !listed {
					log.Printf("start: removing %s/%q (no such version, or an old thumbnail)", m.ID, f.Name())
					os.RemoveAll(filepath.Join(s.dir, m.ID, f.Name()))
				}
			}
		}
		if !aside { // the comments of an older meta.json: their pictures may be of newer ones
			s.sweepComments(m)
		}
	}
}

// asideExt ends the name of a version's folder set aside (v2.unlisted, v2.unlisted-2): never read, never removed here.
const asideExt = ".unlisted"

// placing names the file in .tmp that says a publish is between putting version n's folder in place and writing the meta
// that lists it: there later, the folder is of a publish cut off, not one an older meta.json doesn't know.
func placing(id string, n int) string { return fmt.Sprintf("placing-%s-v%d", id, n) }

// asideNewer renames the folders of versions newer than any number m's artifact used, by its meta.json: an older copy
// of it was put back by hand (from Time Machine, say). They are kept, for a person; their numbers are used (m.LastVersion, written here: m as it was read), of those
// set aside before too, should that write have failed. A publish cut off (placing) is removed instead, if it can be.
// dir: the artifact's folder, in the trash maybe. Under s.mu.
func (s *Store) asideNewer(dir string, m *Meta) error {
	ents, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	top, last := max(m.Version, m.LastVersion), m.LastVersion
	for _, e := range ents {
		if v, _, ok := strings.Cut(e.Name(), asideExt); ok {
			if n, _ := versionOf(v); n > top {
				m.LastVersion = max(m.LastVersion, n)
			}
			continue
		}
		n, _ := versionOf(e.Name())
		if n <= top || e.Name() != fmt.Sprintf("v%d", n) {
			continue
		}
		if _, err := os.Lstat(filepath.Join(s.dir, ".tmp", placing(m.ID, n))); err == nil {
			log.Printf("removing %s/%s (its publish was cut off)", m.ID, e.Name())
			if os.RemoveAll(filepath.Join(dir, e.Name())) == nil {
				continue
			}
		}
		to := e.Name() + asideExt
		for i := 2; ; i++ {
			if _, err := os.Lstat(filepath.Join(dir, to)); errors.Is(err, fs.ErrNotExist) {
				break
			} else if err != nil {
				return err
			}
			to = fmt.Sprintf("%s%s-%d", e.Name(), asideExt, i)
		}
		if err := os.Rename(filepath.Join(dir, e.Name()), filepath.Join(dir, to)); err != nil {
			return err
		}
		log.Printf("%s/%s isn't in its meta.json (an older copy of it put back?): kept as %s, not listed. Publish its files again to have them back, or remove that folder", m.ID, e.Name(), to)
		m.LastVersion = max(m.LastVersion, n)
	}
	if m.LastVersion == last {
		return nil
	}
	if err := writeMetaSynced(filepath.Join(dir, "meta.json"), m); err != nil && !errors.Is(err, ErrUnsynced) {
		return err
	}
	return nil
}

// versionOf is the version a name in an artifact's folder belongs to, exactly as the store writes it: v<N> (its
// files) or its thumbnail; old: a thumbnail of a kind no longer used. 0 for any other name.
func versionOf(name string) (n int, old bool) {
	for i, f := range []string{"v%d", thumbFile, thumbFailed, boardThumbFile, boardThumbFailed, coverDir, "thumb2-v%d.jpg", "thumb2-v%d.failed", "thumb-v%d.jpg", "thumb-v%d.failed"} {
		if _, err := fmt.Sscanf(name, f, &n); err == nil && n > 0 && fmt.Sprintf(f, n) == name {
			return n, i >= 6
		}
	}
	return 0, false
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
	if !utf8.ValidString(p) { // meta.json (JSON) would hold another name than the disk: the file couldn't be opened
		return "", Words{"ファイル名が UTF-8 ではありません：" + strconv.QuoteToASCII(p), "file name is not UTF-8: " + strconv.QuoteToASCII(p)}
	}
	p = path.Clean(strings.TrimPrefix(strings.ReplaceAll(p, "\\", "/"), "./"))
	if p == "." || !filepath.IsLocal(filepath.FromSlash(p)) {
		return "", fmt.Errorf("invalid file path %q", p)
	}
	if strings.HasPrefix(p, ".") || strings.Contains(p, "/.") {
		return "", fmt.Errorf("invalid file path %q: names starting with a dot are not accepted", p)
	}
	return p, nil
}

// cleanProject checks a project name: trimmed, no control characters, at most 64 characters. "" is none.
func cleanProject(p string) (string, error) {
	p = strings.TrimSpace(p)
	if utf8.RuneCountInString(p) > 64 || strings.ContainsFunc(p, unicode.IsControl) {
		return "", fmt.Errorf("%w %q (at most 64 characters, no control characters)", ErrBadProject, p)
	}
	return p, nil
}

// projectSpelling returns p as an existing project spells it, ignoring case, so "ArtiTail" joins "artitail"
// (there is no rename screen to merge them later). Not as self spells it: then its own case can change.
// p itself wins when some artifact already spells it so: else one other spelling would take over the project.
// Only the projects of artifacts d may touch: a bot doesn't learn how the owner spells theirs. And a person's
// don't join a bot's spelling (a bot spells as it likes; the owner's stays the owner's).
// Called under s.mu, with the write that stores it: two first publishes spelled differently get one spelling.
func (s *Store) projectSpelling(p, self string, d Device) string {
	if p == "" {
		return ""
	}
	found := p
	ents, _ := os.ReadDir(s.dir)
	for _, e := range ents {
		m, err := s.get(e.Name())
		if err != nil || !d.may(m) || m.ID == self || !strings.EqualFold(m.Project, p) || !d.Bot && m.CreatorBot {
			continue
		}
		if m.Project == p {
			return p
		}
		if found == p {
			found = m.Project
		}
	}
	return found
}

// Limits of a meta, the same for publishing, editing and importing a backup: what's published can be restored.
const MetaMaxText = 64 << 10 // title, description and tags together: List sends them all each time

var metaMax = 8 << 20 // meta.json as compact JSON, which grows with versions × files (List reads every one)

// Change notes are plain, single-line text. The same bound applies to publishes and backup imports.
const ChangeNoteMax = 200

var ErrChangeNote = Words{"変更説明は改行・制御文字なしの200文字以内で書いてください", "A change note must be at most 200 characters, without line breaks or control characters"}

func checkChangeNote(s string) error {
	if !utf8.ValidString(s) || utf8.RuneCountInString(s) > ChangeNoteMax || strings.ContainsFunc(s, func(r rune) bool { return unicode.IsControl(r) || r == '\u2028' || r == '\u2029' }) {
		return ErrChangeNote
	}
	return nil
}

func checkMeta(m *Meta) error {
	for _, v := range m.Versions {
		if err := checkChangeNote(v.ChangeNote); err != nil {
			return err
		}
	}
	if len(m.Title)+len(m.Description)+len(strings.Join(m.Tags, "")) > MetaMaxText {
		return ErrMetaText
	}
	if err := checkComments(m); err != nil {
		return fmt.Errorf("comments: %w", err)
	}
	if b, _ := json.Marshal(fileOf(m)); len(b) > metaMax { // its requests too
		return ErrMetaSize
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

// FoldName is a file name as the disk tells names apart: macOS ignores case and Unicode normal form
// (café typed two ways is one file).
func FoldName(p string) string { return strings.ToLower(norm.NFC.String(p)) }

// pathless keeps this Mac's paths (the data folder is in the home folder, named after the user) out of an
// error the client caused, which goes back to it; the whole error is logged. Other disk errors are the
// server's: httpErr answers them 500 without their text.
func pathless(err error) error {
	if pe := (*fs.PathError)(nil); errors.As(err, &pe) {
		log.Printf("store: %q", err)
		return fmt.Errorf("%s failed: %w", pe.Op, pe.Err)
	}
	return err
}

// Publish creates a new artifact (in.ID == "") or a new version of in.ID.
// add is called with put to stream files in; in is read after add returns so
// callers may fill metadata while parsing (multipart field order is arbitrary).
func (s *Store) Publish(in *Meta, add func(put func(name string, r io.Reader) error) error) (*Meta, error) {
	if in.Bot && in.Creator == "" { // botGuard answers first; never count the artifacts with no creator as its
		return nil, ErrWhoIs
	}
	s.mu.Lock() // a retry of one done: its answer, before the files are read
	m, ok, err := s.replayed(in, true)
	s.mu.Unlock()
	if ok {
		return m, err
	}
	if in.Bot && err == nil && s.usedBy(in.Creator) >= botQuota { // errLater: a retry, maybe; checked under the lock
		return nil, ErrBotFull
	}
	tmp, err := os.MkdirTemp(filepath.Join(s.dir, ".tmp"), "up-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmp)

	var files []string
	seen := map[string]bool{}
	room := &RoomWriter{Dir: tmp} // one for the whole upload: its files may each be small
	put := func(name string, r io.Reader) error {
		if len(files) >= MaxFiles { // before it is made: empty files, by the hundred thousand, cost no bytes
			return ErrVersionFiles
		}
		p, err := cleanPath(name)
		if err != nil {
			return err
		}
		if k := FoldName(p); seen[k] {
			return fmt.Errorf("duplicate file name: %s", p)
		} else {
			seen[k] = true
		}
		dst := filepath.Join(tmp, filepath.FromSlash(p))
		// Errors here are the name's, most likely (too long, a file where a folder is wanted): said without the path
		if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
			return pathless(err)
		}
		// O_EXCL: a name this disk folds onto an earlier one (σ and ς, say) that FoldName missed is refused,
		// never written over it
		f, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if errors.Is(err, fs.ErrExist) {
			return fmt.Errorf("duplicate file name: %s (the server's disk takes it for the same name as another file)", p)
		} else if err != nil {
			return pathless(err)
		}
		room.W = f
		if _, err := io.Copy(room, r); err != nil {
			f.Close()
			return err
		}
		files = append(files, p)
		return f.Close()
	}
	if err := add(put); err != nil {
		// The same request done meanwhile (sent twice at once): that answer, not this error (a patch_artifact retry
		// finds its edits already made). Its key used for another artifact: this error (a refusal is logged as one).
		s.mu.Lock()
		m, ok, rerr := s.replayed(in, false)
		s.mu.Unlock()
		if ok && rerr == nil {
			return m, nil
		}
		return nil, err
	}
	if len(files) == 0 {
		return nil, ErrNoFiles
	}
	in.ChangeNote = strings.TrimSpace(in.ChangeNote) // then checked: a line break that ends it isn't one in it (MCP's aren't trimmed)
	if err := checkChangeNote(in.ChangeNote); err != nil {
		return nil, err
	}
	if in.Over != 0 && !in.Seen {
		return nil, ErrOverOwner
	} else if in.Over != 0 && (in.Over < 1 || in.Over >= in.BaseVersion) {
		return nil, Words{"over は、base_version（上書きする最新の版）より前の版にしてください", "over: a version before base_version (the latest, saved over), which it needs"}
	}
	// a board the app couldn't draw or edit is refused here, not found broken there; shows: a file a board sent
	// shows (folded), and that board
	shows, boards := map[string]string{}, 0
	for _, p := range files {
		if IsInk(p) {
			if _, err := readInk(filepath.Join(tmp, filepath.FromSlash(p))); err != nil {
				return nil, err
			}
		}
		if IsBoard(p) {
			boards++
			s, err := checkBoard(filepath.Join(tmp, filepath.FromSlash(p)))
			if err != nil {
				return nil, err
			}
			for _, f := range s {
				shows[FoldName(f)] = p
			}
		}
	}
	// On the disk before any meta lists them (synced in the order they are committed)
	if err := syncTree(tmp); err != nil {
		return nil, err
	}
	sort.Strings(files)
	id := in.ID
	if id != "" && !validID(id) {
		return nil, ErrNotFound
	}
	// Only a new artifact takes a project: agents pass theirs on every publish, and a new version from
	// another repository must not move it (moving is an edit)
	var project string
	if id == "" {
		if project, err = cleanProject(in.Project); err != nil {
			return nil, err
		}
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if m, ok, err := s.replayed(in, false); ok { // again: the same sent twice at once
		return m, err
	}
	// Again, now that no other publish can land: two at once (HTTP and MCP) both passed the check above.
	// ponytail: reads the bot's metas under the lock; a count index if a bot's artifacts run to thousands
	if in.Bot && s.usedBy(in.Creator) >= botQuota {
		return nil, ErrBotFull
	}

	now := time.Now().UTC()
	m = &Meta{Created: now, Creator: in.Creator, CreatorBot: in.Bot}
	if id != "" {
		if m, err = s.get(id); err != nil {
			return nil, err
		}
		if !BotMay(m, in.Creator, in.Bot) { // here, under the lock: a multipart id arrives with the files
			return nil, ErrNotYours
		}
		if in.BaseVersion != 0 && in.BaseVersion != m.Version {
			return nil, fmt.Errorf("%w (the latest is v%d)", ErrBehind, m.Version)
		}
		if err := s.asideNewer(filepath.Join(s.dir, id), m); err != nil { // an older meta.json put back since the start
			return nil, err
		}
		if in.KeepFiles {
			// The owner's handwriting a board sent no longer shows isn't kept: an edit writes a new file and a
			// deleted one is gone, so neither piles up in later versions (nor in their shares). Only when every
			// board of the version was sent: a kept one's handwriting is what it shows.
			old := func(f string) bool { return false }
			if boards > 0 && !slices.ContainsFunc(m.Files, func(f string) bool { return IsBoard(f) && !seen[FoldName(f)] }) {
				old = func(f string) bool { _, shown := shows[FoldName(f)]; return IsHandwriting(f) && !shown }
			}
			if err := s.keep(m, tmp, seen, old, &files); err != nil {
				return nil, err
			}
			if len(files) > MaxFiles {
				return nil, ErrVersionFiles
			}
			entry := m.Entry // stays: kept, or sent again (Index.html for index.html)
			// The one before's entry, which the latest dropped (data.json sent alone became it), sent back as dropped
			// advises: the entry again, so the page comes back with its files. Only over one of a lesser kind: one
			// chosen over it (b.html for a.html) stays
			if n := len(m.Versions); n > 1 && !slices.ContainsFunc(m.Files, func(f string) bool { return FoldName(f) == FoldName(m.Versions[n-2].Entry) }) && seen[FoldName(m.Versions[n-2].Entry)] && entryRank(m.Versions[n-2].Entry) < entryRank(m.Entry) {
				entry = m.Versions[n-2].Entry
			}
			if i := slices.IndexFunc(files, func(f string) bool { return FoldName(f) == FoldName(entry) }); in.Entry == "" && i >= 0 {
				in.Entry = files[i]
			}
		}
		if err := dropsShown(m.Files, files, shows); err != nil {
			return nil, err
		}
	} else {
		b := make([]byte, 6)
		rand.Read(b)
		m.ID = hex.EncodeToString(b)
		m.Project = s.projectSpelling(project, "", Device{in.Creator, in.Bot})
	}
	if t := strings.TrimSpace(in.Title); t != "" {
		m.Title = t
	}
	// A new version keeps them unless they are sent (the owner may have edited them): empty is not sent
	if d := strings.TrimSpace(in.Description); d != "" {
		m.Description = d
	}
	if t := cleanTags(in.Tags); t != nil {
		m.Tags = t
	}
	if in.Related != nil { // nil: kept
		if m.Related, err = s.related(m.ID, in.Related, Device{in.Creator, in.Bot}, Device{m.Creator, m.CreatorBot}); err != nil {
			return nil, err
		}
	}
	m.Entry = pickEntry(in.Entry, files)
	if m.Entry == "" {
		return nil, fmt.Errorf("entry %q is not among uploaded files", in.Entry)
	}
	if m.Title == "" { // what opens: image.jpg of image.jpg and image-2.jpg, not the first by name
		m.Title = m.Entry
	}
	m.Version = max(m.Version, m.LastVersion) + 1
	m.Made = m.Version
	m.Files = files
	m.Updated = now
	m.CreatedBy = in.CreatedBy
	m.Versions = append(m.Versions, VersionInfo{Version: m.Version, Entry: m.Entry, Files: files, Created: now, CreatedBy: in.CreatedBy, Bot: in.Bot, ChangeNote: in.ChangeNote})
	m.Done = false // back on the owner's list: a new version is something to look at
	if in.Seen {
		m.Unseen = 0
	} else if m.Unseen == 0 { // the first not seen stays: the newer ones deleted, it is still unread
		m.Unseen = m.Version
	}
	if id != "" {
		for i, c := range m.Comments { // Over < BaseVersion, the latest: what the versions saved over addressed
			if in.Over != 0 && c.DoneIn > in.Over && !c.ByHand {
				m.Comments[i].DoneIn = 0
			}
		}
		resolve(m, in.Resolves) // in the same write as the version: never marked done by one that didn't land
	}
	asked(in, m)
	if err := checkMeta(m); err != nil {
		return nil, err
	}

	if id == "" {
		if err := s.create(m, tmp); err != nil {
			return nil, err
		}
		s.done(in, m)
		s.told(in, m)
		return m, nil
	}
	vdir := filepath.Join(s.dir, m.ID, fmt.Sprintf("v%d", m.Version))
	mark := filepath.Join(s.dir, ".tmp", placing(m.ID, m.Version))
	if err := os.WriteFile(mark, nil, 0o600); err != nil {
		return nil, err
	}
	if err = os.Rename(tmp, vdir); err == nil {
		if err = syncDir(filepath.Dir(vdir)); err == nil {
			err = s.writeMeta(m.ID, m)
		}
		if err != nil && os.RemoveAll(vdir) != nil { // not published: nothing lists it
			return nil, err // mark stays: the next publish or start tries again to remove the folder
		}
	}
	os.Remove(mark)
	if err != nil {
		return nil, err
	}
	s.done(in, m)
	s.told(in, m)
	return m, nil
}

func (s *Store) told(in, m *Meta) {
	if s.Published != nil {
		s.Published(m.ID, m.Version, in.Creator)
	}
}

// create puts a new artifact in place: its folder, with files (from tmp) and meta, is made in .tmp and goes in
// with one rename, so a crash can't leave the folder without its meta (unlisted, and left out of backups).
// Under s.mu.
func (s *Store) create(m *Meta, tmp string) error {
	stage, err := os.MkdirTemp(filepath.Join(s.dir, ".tmp"), "new-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	dir := filepath.Join(s.dir, m.ID)
	err = os.Rename(tmp, filepath.Join(stage, fmt.Sprintf("v%d", m.Version)))
	if err == nil {
		err = writeMetaSynced(filepath.Join(stage, "meta.json"), m) // and stage's entries: nothing is in place yet
	}
	if err == nil {
		err = os.Rename(stage, dir) // never over another folder: one that isn't empty fails this
	}
	if err == nil {
		if err = syncDir(s.dir); err != nil {
			os.Rename(dir, stage) // not published: taken back out
		}
	}
	return err
}

// keep adds the files of m's latest version that weren't sent (seen holds those, folded) to tmp, as hard links:
// a version's files never change, so they can share them, and take no more room. Under the lock, so it is the
// version the new one follows.
// skip: a file not to keep.
func (s *Store) keep(m *Meta, tmp string, seen map[string]bool, skip func(string) bool, files *[]string) error {
	n := len(*files)
	for _, f := range m.Files {
		if seen[FoldName(f)] || skip(f) {
			continue
		}
		dst := filepath.Join(tmp, filepath.FromSlash(f))
		if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
			return pathless(err)
		}
		src := filepath.Join(s.dir, m.ID, fmt.Sprintf("v%d", m.Version), filepath.FromSlash(f))
		if err := hardLink(src, dst); errors.Is(err, fs.ErrExist) { // a folder sent by its name (a/x.txt, and a kept)
			return fmt.Errorf("duplicate file name: %s (a file kept from the last version, and a folder of that name was sent)", f)
		} else if err != nil { // a disk without hard links (exFAT, FAT): a copy, which takes the room again
			// Its room wasn't in the caller's check, which counted only what was sent.
			// ponytail: copied under the lock (other writes wait); a disk without links is rare.
			if st, err := os.Stat(src); err != nil {
				return pathless(err)
			} else if free, ok := FreeSpace(s.dir); ok && free-st.Size() < DiskSpare {
				return ErrDiskFull
			}
			if err := copyNew(src, dst); err != nil {
				return err
			}
		}
		*files = append(*files, f)
	}
	if len(*files) == n {
		return nil
	}
	sort.Strings(*files)
	return syncTree(tmp) // the new names, before a meta lists them
}

// dropsShown refuses a version that leaves out a file of the last one (before) that a board sent still shows:
// the owner's handwriting, say, which an agent sending the board alone would drop (gone for good: keep_files
// keeps what the latest version has). A file the last version didn't have may be shown (Obsidian's vault).
func dropsShown(before, files []string, shows map[string]string) error {
	if len(shows) == 0 {
		return nil
	}
	has := map[string]bool{}
	for _, f := range files {
		has[FoldName(f)] = true
	}
	for _, f := range before {
		if b, ok := shows[FoldName(f)]; ok && !has[FoldName(f)] {
			return Words{fmt.Sprintf("ボード %.60s が表示する %.60s がこの版にありません。keep_files で前の版のファイルを残すか、そのファイルも送ってください", b, f),
				fmt.Sprintf("board %.60s shows %.60s, which this version leaves out: keep the last version's files (keep_files) or send it too", b, f)}
		}
	}
	return nil
}

// copyNew copies file src to a new file dst, never over another.
func copyNew(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	if _, err := io.Copy(&RoomWriter{Dir: filepath.Dir(dst), W: out}, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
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
	// Prefer what a viewer would open, by kind, shallowest path first, then the first in the order the viewer shows
	// photos (image-2 before image-10).
	return slices.MinFunc(files, func(a, b string) int {
		return cmp.Or(cmp.Compare(entryRank(a), entryRank(b)), cmp.Compare(strings.Count(a, "/"), strings.Count(b, "/")), NatCompare(a, b))
	})
}

// entryRank: what a viewer would open first, lowest: a board (it shows the others, pages too), index.html, then by kind.
func entryRank(f string) int {
	switch {
	case IsBoard(f):
		return 0
	case f == "index.html":
		return 1
	case IsInk(f):
		return 2
	}
	for i, exts := range []string{".html .htm", ".mp4 .mov .m4v .webm", ".mp3 .m4a .wav .aac", ".pdf", ".md .markdown", ".png .jpg .jpeg .gif .webp .svg .heic .heif .avif"} {
		if strings.Contains(exts+" ", strings.ToLower(path.Ext(f))+" ") && path.Ext(f) != "" {
			return 3 + i
		}
	}
	return 9
}

// NatCompare orders file names as the viewer's gallery does: by name without the extension, numbers by value
// (image, image-2, image-10).
func NatCompare(a, b string) int {
	x, y := strings.TrimSuffix(a, path.Ext(a)), strings.TrimSuffix(b, path.Ext(b))
	for x != "" && y != "" {
		i, j := digits(x), digits(y)
		if i > 0 && j > 0 {
			nx, ny := strings.TrimLeft(x[:i], "0"), strings.TrimLeft(y[:j], "0")
			if c := cmp.Or(cmp.Compare(len(nx), len(ny)), strings.Compare(nx, ny)); c != 0 {
				return c
			}
			x, y = x[i:], y[j:]
		} else if x[0] != y[0] {
			return cmp.Compare(x[0], y[0])
		} else {
			x, y = x[1:], y[1:]
		}
	}
	return cmp.Or(cmp.Compare(len(x), len(y)), strings.Compare(a, b))
}

// digits is the length of s's leading run of ASCII digits.
func digits(s string) int {
	if i := strings.IndexFunc(s, func(r rune) bool { return r < '0' || r > '9' }); i >= 0 {
		return i
	}
	return len(s)
}

// ErrUnsynced: written and in place, but its folder couldn't be synced: a power loss may bring back what it replaced.
var ErrUnsynced = errors.New("written, but not synced")

// writeJSONAtomic writes v to name, readable by this user only (share tokens, comments). A failed sync of the
// folder after the rename is logged, not an error: the new content is in place, and callers undo on errors.
func writeJSONAtomic(name string, v any) error {
	if err := WriteJSONSynced(name, v); !errors.Is(err, ErrUnsynced) {
		return err
	}
	return nil
}

// writeMetaSynced writes an artifact's meta.json as WriteJSONSynced does: the one place for meta writes that must
// know they're synced (a first publish, a version delete).
func writeMetaSynced(name string, m *Meta) error {
	return WriteJSONSynced(name, fileOf(m))
}

// WriteJSONSynced is writeJSONAtomic that says ErrUnsynced when the folder's sync fails, for callers that remove
// what the old content lists once the new one is written.
func WriteJSONSynced(name string, v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	return WriteFileSynced(name, b)
}

// WriteFileSynced puts b in name (0600) through a synced temporary file and a rename, then syncs the folder
// (ErrUnsynced when that fails): never a truncated file after a power loss.
func WriteFileSynced(name string, b []byte) error {
	return writeFileSynced(name, b, func() error { return nil })
}

// before: done once b is on the disk, just before it takes name's place; its error stops that.
func writeFileSynced(name string, b []byte, before func() error) error {
	tmp := name + ".tmp"
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	if _, err := f.Write(b); err != nil {
		f.Close()
		return err
	}
	if err := SyncFile(f, true); err != nil { // a power loss must not leave a truncated meta.json (artifact would vanish)
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := before(); err != nil {
		os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, name); err != nil {
		return err
	}
	if err := syncDir(filepath.Dir(name)); err != nil { // the rename itself, for a power loss
		log.Printf("sync %s: %v", filepath.Base(name), err)
		return fmt.Errorf("%w: %w", ErrUnsynced, err)
	}
	return nil
}

// SyncFile puts a file's data or a folder's entries on the drive; full: os.File.Sync (F_FULLFSYNC on macOS, ~10 ms),
// which also flushes the drive's cache, with all that was fsynced before it in it. A variable: a test that publishes
// by the thousand (a fuzz) does without, or stops at one.
var SyncFile = func(f *os.File, full bool) error {
	if full {
		return f.Sync()
	}
	return syscall.Fsync(int(f.Fd()))
}

// fsync: SyncFile, not full. A variable for a test to watch.
var fsync = func(f *os.File) error { return SyncFile(f, false) }

// syncTree makes everything under dir durable before a rename makes it visible: each file and folder is
// fsynced, then one full sync of dir flushes the drive's cache (one per file would take ~6 ms each).
func syncTree(dir string) error {
	err := filepath.WalkDir(dir, func(p string, _ fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		f, err := os.Open(p)
		if err != nil {
			return err
		}
		defer f.Close()
		return fsync(f)
	})
	if err != nil {
		return err
	}
	return syncDir(dir)
}

// syncDir makes a folder's entries (what was renamed into it) durable. A variable for a test to fail.
var syncDir = func(dir string) error {
	f, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer f.Close()
	return SyncFile(f, true)
}

func (s *Store) get(id string) (*Meta, error) {
	if !validID(id) {
		return nil, ErrNotFound
	}
	m, err := readMeta(filepath.Join(s.dir, id))
	if err == nil && m.ID != id { // a folder copied by hand: the original's files would be read, or written, for its
		return nil, fmt.Errorf("its meta.json is for %q (a copied folder?): move the folder %s out of the data folder", m.ID, id)
	}
	return m, err
}

// readMeta reads the meta of the artifact whose folder is dir.
func readMeta(dir string) (*Meta, error) {
	b, err := os.ReadFile(filepath.Join(dir, "meta.json"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, ErrNotFound
	} else if err != nil {
		return nil, err
	}
	var m Meta
	f := metaFile{Meta: &m}
	if err := json.Unmarshal(b, &f); err != nil {
		return nil, err
	}
	m.Creator, m.Unseen, m.requests = f.Creator, f.Unseen, f.Requests
	for i := range m.requests {
		if m.requests[i].At.IsZero() { // written before they had one: from now
			m.requests[i].At = time.Now()
		}
	}
	m.Done = m.Done && !m.Kept // in one place, whatever the file (a backup's, too) says
	m.OpenComments = 0         // counted for list_artifacts only; one in a meta.json (a backup's) isn't believed
	if len(m.Versions) == 0 {  // written before version history existed (all were v1)
		m.Versions = []VersionInfo{{Version: m.Version, Entry: m.Entry, Files: m.Files, Created: m.Updated}}
	}
	m.CreatorBot = f.CreatorBot || m.Versions[0].Bot // one written before creator_bot (or a backup's): its first version's
	return &m, nil
}

// Delete moves an artifact and all its versions to the trash (Restore, TrashKeep) if latest is still its newest
// version; ErrStale if not.
func (s *Store) Delete(id string, latest int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	m, err := s.get(id) // also validates id, so the move can't escape the data dir
	if err != nil {
		return err
	}
	if m.Version != latest {
		return ErrStale
	}
	if err := s.asideNewer(filepath.Join(s.dir, id), m); err != nil { // an older meta.json put back since the start
		return err
	}
	// Its numbers stay used: a backup restored later must not serve other files under them
	for _, d := range []string{".deleted", ".trash"} {
		if err := os.MkdirAll(filepath.Join(s.dir, d), 0o700); err != nil {
			return err
		}
	}
	if err := writeJSONAtomic(filepath.Join(s.dir, ".deleted", id), max(m.Version, m.LastVersion)); err != nil {
		return err
	}
	if len(m.requests) > 0 { // a retry from the page or the app is told it's gone, reqKeep from now (Restore: answered)
		s.unlisted(m, 0)
		if err := s.writeMeta(id, m); err != nil {
			return err
		}
	}
	return s.toTrash(id)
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
		return nil, ErrNotFound
	}
	if len(m.Versions) == 1 {
		return nil, ErrOnlyVersion
	}
	m.LastVersion = max(m.LastVersion, m.Version)
	m.Versions = slices.Delete(m.Versions, i, i+1)
	reconcileDone(m)
	s.unlisted(m, v)
	if v == m.Version {
		l := m.Versions[len(m.Versions)-1]
		m.Version, m.Entry, m.Files, m.CreatedBy = l.Version, l.Entry, l.Files, l.CreatedBy
	}
	// Meta first: this write is the delete. Its files go after; what can't is unlisted (never served) and
	// cleared at the next start (sweep), so the delete succeeded either way. They stay while the write may not
	// survive a power loss, which would bring the version back without them. Its links go once the meta is written
	// beside the old one, before it takes its place: a disk that can't be written leaves both.
	b, err := json.MarshalIndent(fileOf(m), "", "  ")
	if err != nil {
		return nil, err
	}
	if err := writeFileSynced(filepath.Join(s.dir, id, "meta.json"), b, func() error { return s.forget(id, v) }); errors.Is(err, ErrUnsynced) {
		return m, nil
	} else if err != nil {
		return nil, err
	}
	dir := filepath.Join(s.dir, id)
	for _, f := range []string{fmt.Sprintf(thumbFile, v), fmt.Sprintf(thumbFailed, v), fmt.Sprintf(boardThumbFile, v), fmt.Sprintf(boardThumbFailed, v)} {
		os.Remove(filepath.Join(dir, f))
	}
	os.RemoveAll(filepath.Join(dir, fmt.Sprintf(coverDir, v)))
	if err := os.RemoveAll(filepath.Join(dir, fmt.Sprintf("v%d", v))); err != nil {
		log.Printf("delete %s v%d: %q (cleared at the next start)", id, v, err)
	}
	return m, nil
}

func (s *Store) forget(id string, v int) error {
	if s.Deleted == nil {
		return nil
	}
	if err := s.Deleted(id, v); err != nil {
		log.Printf("%s v%d: share links not deleted: %v", id, v, err)
		return Words{"公開リンクを削除できなかったので、やめました", "Couldn't delete its share links, so nothing was done"}
	}
	return nil
}

// Edit changes an artifact's title, description and tags; nil keeps one. Files and versions stay, and so does
// Updated (the list's order is by new versions, not by edits).
// tagsWas: the tags as the person saw them (given, may be none): what tags adds to and takes from those is done to the
// ones there now, which another may have changed meanwhile. Not given: tags replaces them all.
// d: who edits; checked here, under the lock, on the artifact written (a bot only edits what it made).
func (s *Store) Edit(id string, d Device, title, description *string, tags *[]string, project *string, related *[]string, tagsWas ...string) (*Meta, error) {
	var p string
	if project != nil {
		var err error
		if p, err = cleanProject(*project); err != nil {
			return nil, err
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	m, err := s.get(id)
	if err != nil {
		return nil, err
	}
	if !d.may(m) {
		return nil, ErrNotYours
	}
	if title != nil {
		if m.Title = strings.TrimSpace(*title); m.Title == "" {
			return nil, ErrNoTitle
		}
	}
	if description != nil {
		m.Description = strings.TrimSpace(*description)
	}
	if project != nil {
		m.Project = s.projectSpelling(p, id, d)
	}
	if tags != nil {
		to, was := cleanTags(*tags), cleanTags(tagsWas)
		if tagsWas != nil && !slices.Equal(m.Tags, was) { // changed meanwhile; else as sent, in its order
			now := slices.DeleteFunc(slices.Clone(m.Tags), func(t string) bool { return slices.Contains(was, t) && !slices.Contains(to, t) })
			to = cleanTags(append(now, slices.DeleteFunc(to, func(t string) bool { return slices.Contains(was, t) })...))
		}
		m.Tags = to
	}
	if related != nil {
		if m.Related, err = s.related(id, *related, d, Device{m.Creator, m.CreatorBot}); err != nil {
			return nil, err
		}
	}
	if err := checkMeta(m); err != nil {
		return nil, err
	}
	return m, s.writeMeta(id, m)
}

// InArtifact runs f under the store lock if version v of the artifact still exists, so writes into its
// directory can't race Delete or DeleteVersion (a thumbnail of a deleted version would stay behind).
func (s *Store) InArtifact(id string, v int, f func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if m, err := s.get(id); err == nil {
		if _, ok := m.At(v); ok {
			f()
		}
	}
}

func (s *Store) Get(id string) (*Meta, error) { return s.get(id) }

// Spaces: one or more, the full-width one a Japanese keyboard types and &nbsp; too (\s is ASCII's only).
var Spaces = regexp.MustCompile(`[\s\p{Z}]+`)

// Fold is s as a search compares it: in any case, however its words are spaced.
func Fold(s string) string { return strings.ToLower(Spaces.ReplaceAllString(s, " ")) }

// List returns artifacts newest first, filtered by a substring query and/or tag.
func (s *Store) List(q, tag, project string) ([]*Meta, error) {
	ents, err := os.ReadDir(s.dir)
	if err != nil {
		return nil, err
	}
	q = strings.TrimSpace(Fold(q))
	out := []*Meta{}
	for _, e := range ents {
		m, err := s.get(e.Name())
		if err != nil {
			continue
		}
		if tag != "" && !slices.Contains(m.Tags, tag) || project != "" && !strings.EqualFold(m.Project, project) {
			continue
		}
		if q != "" && !strings.Contains(Fold(strings.Join([]string{m.Title, m.Description, strings.Join(m.Tags, " "), m.Entry, m.Project}, "\x00")), q) {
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
	return s.OpenOf(m, version, name)
}

// OpenOf is Open for a meta read already: many files of one artifact, without its meta.json read for each.
func (s *Store) OpenOf(m *Meta, version int, name string) (*os.File, error) {
	if version <= 0 {
		version = m.Version
	}
	p, err := cleanPath(name)
	if _, ok := m.At(version); err != nil || !ok {
		return nil, ErrNotFound
	}
	f, err := os.Open(filepath.Join(s.dir, m.ID, fmt.Sprintf("v%d", version), filepath.FromSlash(p)))
	if err != nil {
		return nil, ErrNotFound
	}
	if st, err := f.Stat(); err != nil || st.IsDir() {
		f.Close()
		return nil, ErrNotFound
	}
	return f, nil
}

var DiskSpare int64 = 2 << 30 // left free after an upload

// MaxFiles is the most files a version holds (sent, kept, or in a backup).
const MaxFiles = 10_000

var ErrVersionFiles = Words{fmt.Sprintf("1 つの版に入れられるファイルは %d 個までです", MaxFiles), fmt.Sprintf("A version holds %d files at most", MaxFiles)}

// RoomWriter writes to W, and fails with ErrDiskFull once the disk holding Dir has less than Spare (0:
// DiskSpare) left, looked at every roomEvery bytes. The check before a write counts only its own size, which may
// be unknown, while others write too.
type RoomWriter struct {
	Dir   string
	Spare int64
	W     io.Writer
	n     int64
}

var roomEvery int64 = 64 << 20

func (w *RoomWriter) Write(p []byte) (int, error) {
	if w.n += int64(len(p)); w.n >= roomEvery {
		w.n = 0
		spare := w.Spare
		if spare == 0 {
			spare = DiskSpare
		}
		if free, ok := FreeSpace(w.Dir); ok && free < spare {
			return 0, ErrDiskFull
		}
	}
	return w.W.Write(p)
}

// ErrDiskFull: the disk would have less than DiskSpare left.
var ErrDiskFull = Words{"サーバーのディスクの空きが足りません", "The server is short of free disk space"}

// FreeSpace: what the disk holding dir has left (a variable, so tests don't hang on the disk's real room).
var FreeSpace = func(dir string) (int64, bool) {
	var st syscall.Statfs_t
	if syscall.Statfs(dir, &st) != nil {
		return 0, false
	}
	return int64(st.Bavail) * int64(st.Bsize), true
}
