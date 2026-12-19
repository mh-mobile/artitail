package server

import (
	"bytes"
	"cmp"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"artitail/internal/store"
)

// Push tells the owner's iPhones (the iOS app) of each artifact and version published, through Apple's push
// service (APNs). Apple is given the artifact's id, the version and one of two fixed texts, never a title: the
// phone reads that over the tailnet itself (ios/ArtiTailNotify). The key is the owner's APNs key from the Apple
// developer site, AuthKey_<key id>.p8, put in the state folder by hand; with none, there is no Push.
type Push struct {
	key   *ecdsa.PrivateKey
	keyID string
	file  string // the phones, in the data folder
	// Hosts: Apple's, by the app's build (a debug build is sandbox); tests: a fake
	Hosts  map[string]string
	Client *http.Client
	// Waits: before each try again, when Apple wasn't reached or said to try later
	Waits []time.Duration

	mu     sync.Mutex
	list   []PushTarget
	tokens map[string]bearer // by team
	newest map[string]int    // the version last told of, by artifact: an older one isn't sent after it
}

// PushTarget: an iPhone the owner's app registered
type PushTarget struct {
	Token string `json:"token"`
	Team  string `json:"team"`            // the app's team, which the key is of
	Env   string `json:"env"`             // sandbox | production
	Node  string `json:"node"`            // the device: not told of what it published itself
	Topic string `json:"topic,omitempty"` // the app's bundle id: each one who builds it has their own (empty: pushTopic)
}

type bearer struct {
	jwt  string
	made time.Time
}

const pushTopic = "io.github.mh-mobile.artitail" // the app's bundle id (ios/Config/Signing.xcconfig), for apps that don't say theirs

var (
	keyFile  = regexp.MustCompile(`^AuthKey_([A-Z0-9]{10})\.p8$`)
	teamID   = regexp.MustCompile(`^[A-Z0-9]{10}$`)
	devToken = regexp.MustCompile(`^[0-9a-f]{64,200}$`)
	bundleID = regexp.MustCompile(`^[A-Za-z0-9-]+(\.[A-Za-z0-9-]+)+$`)
)

// LoadPush reads the APNs key in dir and the phones in file; nil (and no error) when no key is there.
func LoadPush(dir, file string) (*Push, error) {
	names, _ := filepath.Glob(filepath.Join(dir, "AuthKey_*.p8"))
	slices.Sort(names)
	var name, id string
	for _, n := range names {
		if m := keyFile.FindStringSubmatch(filepath.Base(n)); m != nil {
			name, id = n, m[1]
			break
		}
	}
	if name == "" {
		return nil, nil
	}
	if fi, err := os.Stat(name); err == nil && fi.Mode().Perm()&0o077 != 0 {
		log.Printf("push: %s can be read by other users of this Mac: chmod 600 it", filepath.Base(name))
	}
	b, err := os.ReadFile(name)
	if err != nil {
		return nil, err
	}
	blk, _ := pem.Decode(b)
	if blk == nil {
		return nil, fmt.Errorf("push: %s is not a .p8 key", filepath.Base(name))
	}
	k, err := x509.ParsePKCS8PrivateKey(blk.Bytes)
	ec, ok := k.(*ecdsa.PrivateKey)
	if err != nil || !ok || ec.Curve != elliptic.P256() { // APNs signs with P-256: another curve's signature won't fit
		return nil, fmt.Errorf("push: %s is not an APNs key", filepath.Base(name))
	}
	p := &Push{key: ec, keyID: id, file: file, tokens: map[string]bearer{}, newest: map[string]int{},
		Waits:  []time.Duration{5 * time.Second, 30 * time.Second, 3 * time.Minute, 15 * time.Minute, time.Hour},
		Hosts:  map[string]string{"sandbox": "https://api.sandbox.push.apple.com", "production": "https://api.push.apple.com"},
		Client: &http.Client{Timeout: 20 * time.Second}}
	if b, err := os.ReadFile(file); err == nil {
		if json.Unmarshal(b, &p.list) != nil {
			log.Printf("push: %s is unreadable; starting with no phones", file)
			p.list = nil
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	log.Printf("push: on (key %s, %d phones)", id, len(p.list))
	return p, nil
}

// Add keeps t, the one target of its device (a new token replaces the last). The same token again keeps the host
// Apple took it at: the app says which by how it was built, and can be wrong (see send)
func (p *Push) Add(t PushTarget) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if i := slices.IndexFunc(p.list, func(x PushTarget) bool { return x.Token == t.Token }); i >= 0 {
		if t.Env = p.list[i].Env; t == p.list[i] {
			return nil // said each time the app is opened
		}
	}
	list := slices.DeleteFunc(slices.Clone(p.list), func(x PushTarget) bool { return x.Token == t.Token || x.Node == t.Node })
	return p.save(append(list, t))
}

// appIDs are the apps that registered, as Apple names one (team.bundle id)
func (p *Push) appIDs() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	var ids []string
	for _, t := range p.list {
		if id := t.Team + "." + cmp.Or(t.Topic, pushTopic); !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	return ids
}

// Under p.mu
func (p *Push) save(list []PushTarget) error {
	if err := store.WriteJSONSynced(p.file, list); err != nil && !errors.Is(err, store.ErrUnsynced) {
		return err
	}
	p.list = list
	return nil
}

func (p *Push) drop(token string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := p.save(slices.DeleteFunc(slices.Clone(p.list), func(x PushTarget) bool { return x.Token == token })); err != nil {
		log.Printf("push: %v", err)
	}
}

// moved: Apple took token at env's host, not the one the app said
func (p *Push) moved(token, env string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	list := slices.Clone(p.list)
	for i := range list {
		if list[i].Token == token {
			list[i].Env = env
		}
	}
	if err := p.save(list); err != nil {
		log.Printf("push: %v", err)
	}
}

// Published is store.Store's: it sends, without holding up the publish.
func (p *Push) Published(id string, v int, by string) {
	p.mu.Lock()
	p.newest[id] = v
	to := slices.DeleteFunc(slices.Clone(p.list), func(t PushTarget) bool { return by != "" && t.Node == by })
	p.mu.Unlock()
	for _, t := range to {
		go p.send(t, id, v)
	}
}

// send tells t of it: tried at the other of Apple's hosts too when its token isn't of the one the app said (a debug
// build's is sandbox's, a TestFlight one's isn't), and again after a while when Apple wasn't reached or was busy.
// ponytail: the tries waiting go with a restart; kept in a file if notifications are missed over those.
func (p *Push) send(t PushTarget, id string, v int) {
	for i := 0; ; i++ {
		status, why, err := p.post(t, id, v)
		if why == "BadDeviceToken" { // of the other host, or of none
			other := t
			other.Env = map[string]string{"sandbox": "production", "production": "sandbox"}[t.Env]
			s, w, e := p.post(other, id, v)
			if s == 200 {
				p.moved(t.Token, other.Env)
			}
			if e != nil || s == 200 || s == 410 || later(s, w) { // else it knows nothing of it either, or refuses our key
				t, status, why, err = other, s, w, e
			}
		}
		if why == "ExpiredProviderToken" || why == "InvalidProviderToken" {
			p.mu.Lock()
			delete(p.tokens, t.Team)
			p.mu.Unlock()
		}
		if status == 200 {
			return
		}
		if err != nil {
			log.Printf("push: to %s…: %v", t.Token[:8], err)
		} else {
			log.Printf("push: to %s…: %d %s", t.Token[:8], status, why)
		}
		if status == 410 || why == "BadDeviceToken" || why == "DeviceTokenNotForTopic" {
			p.drop(t.Token) // the app is gone, or the token is of another build
			return
		}
		if err == nil && !later(status, why) || i >= len(p.Waits) {
			return
		}
		time.Sleep(p.Waits[i])
		p.mu.Lock()
		old := p.newest[id] != v // a newer one told of meanwhile: this would take its place on the phone
		p.mu.Unlock()
		if old {
			return
		}
	}
}

// later: Apple took neither the push nor offence at it
func later(status int, why string) bool {
	return status == 429 || status >= 500 || why == "ExpiredProviderToken"
}

// post sends it once: Apple's answer and, refused, its reason
func (p *Push) post(t PushTarget, id string, v int) (status int, why string, err error) {
	text := "新しい版" // the app's strings (Localizable.xcstrings): shown as they are if the phone can't read the title
	if v == 1 {
		text = "新しいアーティファクト"
	}
	body, _ := json.Marshal(map[string]any{
		"aps": map[string]any{"alert": map[string]any{"loc-key": text}, "sound": "default", "mutable-content": 1},
		"id":  id, "v": v,
	})
	jwt, err := p.bearer(t.Team)
	if err != nil {
		return 0, "", err
	}
	req, err := http.NewRequest("POST", p.Hosts[t.Env]+"/3/device/"+t.Token, bytes.NewReader(body))
	if err != nil {
		return 0, "", err
	}
	req.Header.Set("authorization", "bearer "+jwt)
	req.Header.Set("apns-topic", cmp.Or(t.Topic, pushTopic))
	req.Header.Set("apns-push-type", "alert")
	req.Header.Set("apns-priority", "10")
	req.Header.Set("apns-collapse-id", id) // a burst of versions: one notification
	req.Header.Set("apns-expiration", fmt.Sprint(time.Now().Add(24*time.Hour).Unix()))
	res, err := p.Client.Do(req)
	if err != nil {
		return 0, "", err
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		var no struct{ Reason string }
		json.NewDecoder(io.LimitReader(res.Body, 4096)).Decode(&no)
		why = no.Reason
	}
	return res.StatusCode, why, nil
}

// bearer: the JWT Apple takes, made again every 40 minutes (Apple refuses one older than an hour, and one made
// more often than every 20)
func (p *Push) bearer(team string) (string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if b, ok := p.tokens[team]; ok && time.Since(b.made) < 40*time.Minute {
		return b.jwt, nil
	}
	now := time.Now()
	jwt, err := apnsJWT(p.key, p.keyID, team, now)
	if err == nil {
		p.tokens[team] = bearer{jwt, now}
	}
	return jwt, err
}

// apnsJWT signs ES256 as JWS wants it: r and s, 32 bytes each (not ASN.1)
func apnsJWT(key *ecdsa.PrivateKey, keyID, team string, now time.Time) (string, error) {
	enc := base64.RawURLEncoding.EncodeToString
	h, _ := json.Marshal(map[string]string{"alg": "ES256", "kid": keyID})
	c, _ := json.Marshal(map[string]any{"iss": team, "iat": now.Unix()})
	msg := enc(h) + "." + enc(c)
	sum := sha256.Sum256([]byte(msg))
	r, s, err := ecdsa.Sign(rand.Reader, key, sum[:])
	if err != nil {
		return "", err
	}
	sig := make([]byte, 64)
	r.FillBytes(sig[:32])
	s.FillBytes(sig[32:])
	return msg + "." + enc(sig), nil
}

func (a *App) pushRoutes(mux *http.ServeMux) {
	// iOS's universal links: a link to the page (with any #id) opens in the apps registered below. The phone reads
	// this itself (the app's applinks ?mode=developer): Apple's CDN can't reach a tailnet.
	mux.HandleFunc("GET /.well-known/apple-app-site-association", func(w http.ResponseWriter, r *http.Request) {
		var ids []string
		if a.Push != nil {
			ids = a.Push.appIDs()
		}
		if len(ids) == 0 {
			http.NotFound(w, r)
			return
		}
		writeJSON(w, map[string]any{"applinks": map[string]any{"details": []any{
			map[string]any{"appIDs": ids, "components": []any{map[string]string{"/": "/"}}},
		}}})
	})
	// The owner's app, on a phone: tell it of what's published. {"on": false}: no key on this Mac.
	mux.HandleFunc("POST /api/push", uiOnly(a.ownerOnly(func(w http.ResponseWriter, r *http.Request) {
		var t PushTarget
		if !decodeBody(w, r, &t) {
			return
		}
		t.Token = strings.ToLower(t.Token)
		if !devToken.MatchString(t.Token) || !teamID.MatchString(t.Team) || (t.Env != "sandbox" && t.Env != "production") ||
			(t.Topic != "" && (len(t.Topic) > 155 || !bundleID.MatchString(t.Topic))) {
			http.Error(w, "token, team, env or topic is not one Apple gives", http.StatusBadRequest)
			return
		}
		if a.Push == nil {
			writeJSON(w, map[string]bool{"on": false})
			return
		}
		t.Node, _ = a.device(r)
		if err := a.Push.Add(t); err != nil {
			a.httpErr(w, r, err)
			return
		}
		writeJSON(w, map[string]bool{"on": true})
	})))
}
