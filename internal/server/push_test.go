package server

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

type apnsReq struct {
	path   string
	header http.Header
	body   []byte
}

// A fake APNs: what each phone was sent; gone: tokens whose app was removed (410)
func fakeAPNs(t *testing.T, gone map[string]bool) (*httptest.Server, chan apnsReq) {
	got := make(chan apnsReq, 10)
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		removed := gone[strings.TrimPrefix(r.URL.Path, "/3/device/")] // read before the test is told: it changes gone next
		got <- apnsReq{r.URL.Path, r.Header.Clone(), b}
		if removed {
			w.WriteHeader(410)
			w.Write([]byte(`{"reason":"Unregistered"}`))
		}
	}))
	srv.EnableHTTP2 = true
	srv.StartTLS()
	t.Cleanup(srv.Close)
	return srv, got
}

func pushKey(t *testing.T, dir string) *ecdsa.PrivateKey {
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	der, _ := x509.MarshalPKCS8PrivateKey(k)
	if err := os.WriteFile(filepath.Join(dir, "AuthKey_KEY1234567.p8"), pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}), 0o600); err != nil {
		t.Fatal(err)
	}
	return k
}

// verifyJWT checks Apple's provider token: ES256 over r||s (64 bytes), the key id and the team
func verifyJWT(t *testing.T, jwt string, pub *ecdsa.PublicKey, kid, team string) {
	t.Helper()
	parts := strings.Split(jwt, ".")
	if len(parts) != 3 {
		t.Fatalf("jwt %q", jwt)
	}
	dec := base64.RawURLEncoding.DecodeString
	h, _ := dec(parts[0])
	c, _ := dec(parts[1])
	sig, _ := dec(parts[2])
	var hd, cl map[string]any
	json.Unmarshal(h, &hd)
	json.Unmarshal(c, &cl)
	if hd["alg"] != "ES256" || hd["kid"] != kid || cl["iss"] != team || cl["iat"] == nil {
		t.Fatalf("jwt header %s claims %s", h, c)
	}
	sum := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if len(sig) != 64 || !ecdsa.Verify(pub, sum[:], new(big.Int).SetBytes(sig[:32]), new(big.Int).SetBytes(sig[32:])) {
		t.Fatalf("jwt signature (%d bytes) doesn't verify", len(sig))
	}
}

// The signature is r||s padded to 32 bytes each: one in about 128 has a short r or s
func TestAPNsJWTSignature(t *testing.T) {
	k, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	for range 500 {
		jwt, err := apnsJWT(k, "KEY1234567", "TEAM123456", time.Now())
		if err != nil {
			t.Fatal(err)
		}
		verifyJWT(t, jwt, &k.PublicKey, "KEY1234567", "TEAM123456")
	}
}

// The owner's phones are told of a new artifact and a new version (never the one that published it), with no
// title; one whose app is gone is dropped
func TestPush(t *testing.T) {
	if p, err := LoadPush(t.TempDir(), filepath.Join(t.TempDir(), ".push.json")); p != nil || err != nil {
		t.Fatalf("no key: %v %v", p, err)
	}
	gone := map[string]bool{}
	srv, got := fakeAPNs(t, gone)
	a, app, _ := newTestApp(t)
	dir := t.TempDir()
	key := pushKey(t, dir)
	file := filepath.Join(a.Store.Dir(), ".push.json")
	p, err := LoadPush(dir, file)
	if err != nil || p == nil {
		t.Fatal(p, err)
	}
	p.Hosts = map[string]string{"sandbox": srv.URL}
	p.Client = srv.Client()
	a.Push, a.Store.Published = p, p.Published
	a.Owner = func(r *http.Request) (bool, error) { return r.Header.Get("X-Owner") != "no", nil }
	a.Node = func(r *http.Request) (string, bool) { return r.Header.Get("X-Node"), false }

	tokA, tokB := strings.Repeat("a1", 32), strings.Repeat("b2", 32)
	regTopic := func(node, token, topic string, hdr ...string) int {
		body := `{"token":"` + token + `","team":"TEAM123456","env":"sandbox","topic":"` + topic + `"}`
		return do(app, "POST", "/api/push", body, append(append([]string{"X-Node", node}, page...), hdr...)...).Code
	}
	reg := func(node, token string, hdr ...string) int { return regTopic(node, token, "", hdr...) } // an older app
	if c := reg("phoneC", strings.Repeat("c3", 32), "X-Owner", "no"); c != 403 {
		t.Fatalf("not the owner: %d", c)
	}
	if c := reg("phoneA", "not-a-token"); c != 400 {
		t.Fatalf("bad token: %d", c)
	}
	for _, bad := range []string{"mine", "com.example.mine/../x", "com..mine", strings.Repeat("a.", 80) + "a"} {
		if c := regTopic("phoneA", tokA, bad); c != 400 {
			t.Fatalf("topic %q: %d", bad, c)
		}
	}
	const aasa = "/.well-known/apple-app-site-association"
	if c := do(app, "GET", aasa, "").Code; c != 404 {
		t.Fatalf("no app yet: %d", c)
	}
	// A: the app built by someone else, under their own bundle id
	if regTopic("phoneA", tokA, "com.example.mine") != 200 || reg("phoneB", tokB) != 200 {
		t.Fatal("register")
	}
	if b := do(app, "GET", aasa, "").Body.String(); b != `{"applinks":{"details":[{"appIDs":["TEAM123456.com.example.mine","TEAM123456.`+pushTopic+`"],"components":[{"/":"/"}]}]}}`+"\n" {
		t.Fatalf("universal links: %s", b)
	}

	next := func() apnsReq {
		t.Helper()
		select {
		case r := <-got:
			return r
		case <-time.After(5 * time.Second):
			t.Fatal("nothing sent")
		}
		return apnsReq{}
	}
	none := func() {
		t.Helper()
		select {
		case r := <-got:
			t.Fatalf("also sent to %s", r.path)
		case <-time.After(300 * time.Millisecond):
		}
	}
	type payload struct {
		Aps struct {
			Alert struct {
				LocKey string `json:"loc-key"`
			}
			MutableContent int `json:"mutable-content"`
		}
		ID string
		V  int
	}

	body, ct := multipartBody(t, map[string]string{"title": "誰にも見せないタイトル"}, map[string]string{"index.html": "x"})
	rec := post(app, body, ct, "X-Node", "phoneA")
	var out struct{ Artifact struct{ ID string } }
	json.Unmarshal(rec.Body.Bytes(), &out)
	r := next()
	none() // phoneA published it
	if r.path != "/3/device/"+tokB {
		t.Fatalf("sent to %s", r.path)
	}
	if r.header.Get("apns-topic") != pushTopic || r.header.Get("apns-push-type") != "alert" || r.header.Get("apns-collapse-id") != out.Artifact.ID {
		t.Fatalf("headers %v", r.header)
	}
	verifyJWT(t, strings.TrimPrefix(r.header.Get("authorization"), "bearer "), &key.PublicKey, "KEY1234567", "TEAM123456")
	if strings.Contains(string(r.body), "誰にも") || strings.Contains(string(r.body), "index.html") {
		t.Fatalf("Apple was given the title or a file: %s", r.body)
	}
	var pl payload
	json.Unmarshal(r.body, &pl)
	if pl.ID != out.Artifact.ID || pl.V != 1 || pl.Aps.Alert.LocKey != "新しいアーティファクト" || pl.Aps.MutableContent != 1 {
		t.Fatalf("payload %s", r.body)
	}

	// A new version from the Mac (no phone): both phones; B's app is gone, and B with it
	gone[tokB] = true
	publish(t, app, out.Artifact.ID, map[string]string{"index.html": "y"})
	seen := map[string]bool{}
	for range 2 {
		r := next()
		seen[r.path] = true
		if want := map[string]string{"/3/device/" + tokA: "com.example.mine", "/3/device/" + tokB: pushTopic}[r.path]; r.header.Get("apns-topic") != want {
			t.Fatalf("%s: topic %q, want %q", r.path, r.header.Get("apns-topic"), want)
		}
		json.Unmarshal(r.body, &pl)
		if pl.V != 2 || pl.Aps.Alert.LocKey != "新しい版" {
			t.Fatalf("payload %s", r.body)
		}
	}
	if !seen["/3/device/"+tokA] || !seen["/3/device/"+tokB] {
		t.Fatalf("sent to %v", seen)
	}
	for i := 0; ; i++ {
		b, _ := os.ReadFile(file)
		if !strings.Contains(string(b), tokB) && strings.Contains(string(b), tokA) {
			break
		}
		if i == 50 {
			t.Fatalf("B kept: %s", b)
		}
		time.Sleep(20 * time.Millisecond)
	}
	if fi, _ := os.Stat(file); fi.Mode().Perm() != 0o600 {
		t.Fatalf("%s is %v", file, fi.Mode())
	}

	// A phone's new token replaces its last
	tokA2 := strings.Repeat("d4", 32)
	reg("phoneA", tokA2)
	if b, _ := os.ReadFile(file); strings.Contains(string(b), tokA) || !strings.Contains(string(b), tokA2) {
		t.Fatalf("phones %s", b)
	}
}

// A token of Apple's other host is found there and remembered, though the app says the first again; Apple busy or not
// reached: tried again; a version since told of isn't sent after the newer; one Apple knows nowhere is dropped
func TestPushTriesAgain(t *testing.T) {
	dir := t.TempDir()
	pushKey(t, dir)
	file := filepath.Join(dir, ".push.json")
	p, err := LoadPush(dir, file)
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var got []string
	answer := func(string, int) (int, string) { return 200, "" }
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var b struct{ V int }
		json.NewDecoder(r.Body).Decode(&b)
		env, _, _ := strings.Cut(r.URL.Path[1:], "/")
		mu.Lock()
		got = append(got, fmt.Sprint(env, b.V))
		c, why := answer(env, b.V)
		mu.Unlock()
		w.WriteHeader(c)
		if why != "" {
			fmt.Fprintf(w, `{"reason":%q}`, why)
		}
	}))
	defer srv.Close()
	p.Hosts = map[string]string{"sandbox": srv.URL + "/sandbox", "production": srv.URL + "/production"}
	p.Waits = []time.Duration{time.Millisecond, time.Millisecond}
	phone := PushTarget{Token: strings.Repeat("a1", 32), Team: "TEAM123456", Env: "sandbox", Node: "n"}
	tell := func(v int, f func(string, int) (int, string)) string {
		t.Helper()
		mu.Lock()
		got, answer = nil, f
		mu.Unlock()
		p.newest["x"] = v
		p.send(p.list[0], "x", v)
		return strings.Join(got, " ")
	}
	if err := p.Add(phone); err != nil {
		t.Fatal(err)
	}
	prod := func(env string, _ int) (int, string) {
		if env == "production" {
			return 200, ""
		}
		return 400, "BadDeviceToken"
	}
	if g := tell(1, prod); g != "sandbox1 production1" {
		t.Fatal(g)
	}
	if err := p.Add(phone); err != nil { // the app opened again
		t.Fatal(err)
	}
	if g := tell(2, prod); g != "production2" {
		t.Fatal(g)
	}
	n := 0
	if g := tell(3, func(string, int) (int, string) { // busy, then not
		if n++; n < 3 {
			return 503, "ServiceUnavailable"
		}
		return 200, ""
	}); g != "production3 production3 production3" {
		t.Fatal(g)
	}
	if g := tell(4, func(string, int) (int, string) { return 500, "" }); g != "production4 production4 production4" || len(p.list) != 1 {
		t.Fatal(g, p.list)
	}
	if g := tell(5, func(string, int) (int, string) { p.newest["x"] = 6; return 503, "" }); g != "production5" {
		t.Fatal(g)
	}
	if g := tell(7, func(string, int) (int, string) { return 403, "TopicDisallowed" }); g != "production7" || len(p.list) != 1 {
		t.Fatal(g, p.list)
	}
	host := p.Hosts["production"]
	p.Hosts["production"] = "http://127.0.0.1:1" // not reached
	if g := tell(8, prod); g != "" || len(p.list) != 1 {
		t.Fatal(g, p.list)
	}
	p.Hosts["production"] = host
	if g := tell(9, func(env string, _ int) (int, string) { // the other host refuses the key: the first's word stands
		if env == "sandbox" {
			return 403, "BadEnvironmentKeyInToken"
		}
		return 400, "BadDeviceToken"
	}); g != "production9 sandbox9" || len(p.list) != 0 {
		t.Fatal(g, p.list)
	}
}

// A key on another curve than P-256 is refused when loaded, not a panic at the first push
func TestPushAppIDs(t *testing.T) {
	p := &Push{list: []PushTarget{{Team: "TEAM123456"}, {Team: "TEAM123456", Topic: pushTopic}, {Team: "TEAM654321", Topic: "com.example.mine"}}}
	if got := p.appIDs(); !slices.Equal(got, []string{"TEAM123456." + pushTopic, "TEAM654321.com.example.mine"}) {
		t.Fatal(got)
	}
}

func TestPushKeyCurve(t *testing.T) {
	dir := t.TempDir()
	k, _ := ecdsa.GenerateKey(elliptic.P384(), rand.Reader)
	der, _ := x509.MarshalPKCS8PrivateKey(k)
	os.WriteFile(filepath.Join(dir, "AuthKey_KEY1234567.p8"), pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}), 0o600)
	if p, err := LoadPush(dir, filepath.Join(dir, ".push.json")); p != nil || err == nil {
		t.Errorf("P-384: %v %v", p, err)
	}
}
