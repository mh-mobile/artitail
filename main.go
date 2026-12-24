// ArtiTail stores agent-made artifacts and serves them on your tailnet.
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"sync/atomic"
	"syscall"
	"time"

	"tailscale.com/client/local"
	"tailscale.com/client/tailscale/apitype"
	"tailscale.com/ipn/ipnstate"
	"tailscale.com/tsnet"

	"artitail/internal/server"
	"artitail/internal/store"
)

var version = "dev" // set by -ldflags "-X main.version=..."

func main() {
	cfg, err := os.UserConfigDir()
	if err != nil {
		log.Fatal(err)
	}
	base := filepath.Join(cfg, "artitail") // ~/Library/Application Support/artitail on macOS
	dataDir := flag.String("data", "", "artifact storage directory (default: data, or dev-data with -dev, in "+base+")")
	hostname := flag.String("hostname", "artitail", "tailnet hostname; files are served from <hostname>-files")
	stateDir := flag.String("state", base, "tsnet state directory (holds node private keys)")
	dev := flag.Bool("dev", false, "serve on localhost:8080 (app), :8081 (files) and :8082 (share links) instead of the tailnet")
	showVersion := flag.Bool("version", false, "print version and exit")
	claude := flag.String("claude", "", "the claude CLI that answers questions about an artifact (default: found on PATH, in ~/.local/bin, /opt/homebrew/bin or /usr/local/bin)")
	export := flag.String("export", "", "write a backup zip of every artifact to this file (or - for stdout) and exit")
	importZip := flag.String("import", "", "add the artifacts of a backup zip that aren't here yet, and exit (stop the service first)")
	flag.Parse()
	if *showVersion {
		fmt.Println("artitail", version)
		return
	}
	if *dataDir == "" {
		*dataDir = filepath.Join(base, "data")
		if *dev { // never the service's: two processes on one data dir clear each other's uploads (.tmp)
			*dataDir = filepath.Join(base, "dev-data")
		}
	}
	if *export != "" {
		if err := store.ExportTo(*dataDir, *export); err != nil {
			log.Fatal(err)
		}
		return
	}

	lock, err := lockDir(*dataDir)
	if err != nil {
		log.Fatal(err)
	}
	defer lock.Close() // held while running
	st, err := store.NewStore(*dataDir)
	if err != nil {
		log.Fatal(err)
	}
	shares, err := server.LoadShares(filepath.Join(*dataDir, ".shares.json"))
	if err != nil {
		log.Fatal(err)
	}
	st.Deleted = shares.Forget
	if *importZip != "" {
		if err := store.ImportFrom(st, *importZip); err != nil {
			log.Fatal(err)
		}
		return
	}
	server.Version = version
	app := &server.App{Store: st, Shares: shares, Settings: &store.SettingsFile{Path: filepath.Join(*dataDir, ".settings.json")}}
	// claude's empty work folder: nowhere near the tsnet keys (it looks at parent folders for project files)
	cache, err := os.UserCacheDir()
	if err != nil {
		log.Fatal(err)
	}
	askDir := filepath.Join(cache, "artitail", "ask")
	if *dev {
		askDir += "-dev" // each run empties it: never the service's while it answers
	}
	app.Ask = server.NewAsker(*claude, askDir)
	if !*dev { // the dev server never reaches the owner's phones
		if app.Push, err = server.LoadPush(*stateDir, filepath.Join(*dataDir, ".push.json")); err != nil {
			log.Printf("%v: notifications are off until it is put right and artitail restarted", err)
		}
	}
	st.Published = app.Published
	go func() { // claude runs in a process group of its own: stop it with the service, which then exits as the signal would
		sig := make(chan os.Signal, 1)
		signal.Notify(sig, syscall.SIGTERM, syscall.SIGINT)
		s := <-sig
		app.Ask.StopAll()
		signal.Reset()
		syscall.Kill(os.Getpid(), s.(syscall.Signal))
	}()
	var shareLC atomic.Pointer[local.Client] // the share node's, while it runs
	shareDir := filepath.Join(*stateDir, *hostname+"-share")
	app.Share = &server.ShareNode{Settings: app.Settings, Handler: app.ShareHandler,
		Listen: server.FunnelListener(*hostname+"-share", shareDir, filepath.Join(*stateDir, *hostname), func(lc *local.Client) {
			shareLC.Store(lc)
			if lc != nil {
				server.NodeStatus(context.Background(), *hostname+"-share", server.ShareTag, shareDir, lc) // records its tags
			}
		})}

	var appLn, filesLn, shortLn net.Listener
	nodes := func(context.Context) []server.NodeTags { return nil } // -dev: none
	if *dev {
		app.AppURL, app.FilesURL = "http://localhost:8080", "http://localhost:8081"
		appLn = must(net.Listen("tcp", "localhost:8080"))
		filesLn = must(net.Listen("tcp", "localhost:8081"))
		app.Share.Listen = server.DevShareListener                         // localhost:8082
		app.Owner = func(*http.Request) (bool, error) { return true, nil } // localhost: only this Mac reaches it
	} else {
		// Two tailnet nodes = two origins, so artifact HTML can't touch the app.
		var appNode, filesNode *tsnet.Server
		appLn, app.AppURL, appNode = listenTailnet(*hostname, *stateDir)
		filesLn, app.FilesURL, filesNode = listenTailnet(*hostname+"-files", *stateDir)
		// MagicDNS's short name (http://artitail/) has no certificate: port 80, on the tailnet only, sends it on
		shortLn = must(appNode.Listen("tcp", ":80"))
		lc := must(appNode.LocalClient())
		app.Who = func(r *http.Request) string {
			w, err := lc.WhoIs(r.Context(), r.RemoteAddr)
			if err != nil || w.Node == nil {
				return "unknown" // never fail an upload over attribution
			}
			// Device only: the login is often an email address, and responses reach agents' model providers.
			return w.Node.ComputedName
		}
		// The owner is the tailnet user this node belongs to (see isOwnerOf)
		app.Owner = func(r *http.Request) (bool, error) {
			w, err := lc.WhoIs(r.Context(), r.RemoteAddr)
			if err != nil {
				return false, err
			}
			st, err := lc.StatusWithoutPeers(r.Context())
			return err == nil && isOwnerOf(w, st.Self), err
		}
		// A tagged device (Grok Bot) is a bot: it may only publish, and see and change what it made (botOf);
		// on the files host too, asked of that node
		nodeOf := func(lc whoIser) func(*http.Request) (string, bool) {
			return func(r *http.Request) (string, bool) {
				w, err := lc.WhoIs(r.Context(), r.RemoteAddr)
				if err != nil {
					w = nil // can't tell: as a bot
				}
				return botOf(w)
			}
		}
		flc := must(filesNode.LocalClient())
		app.Node, app.FilesNode = nodeOf(lc), nodeOf(flc)
		nodes = func(ctx context.Context) []server.NodeTags {
			return []server.NodeTags{
				server.NodeStatus(ctx, *hostname, server.AppTag, filepath.Join(*stateDir, *hostname), lc),
				server.NodeStatus(ctx, *hostname+"-files", server.AppTag, filepath.Join(*stateDir, *hostname+"-files"), flc),
				server.NodeStatus(ctx, *hostname+"-share", server.ShareTag, shareDir, shareLC.Load()),
			}
		}
		// For keeping ArtiTail's nodes from the owner's other devices: asked by the owner only (the login)
		app.Tailnet = func(r *http.Request) (server.Tailnet, error) {
			w, err := lc.WhoIs(r.Context(), r.RemoteAddr)
			if err != nil || w.UserProfile == nil {
				return server.Tailnet{}, fmt.Errorf("whois: %v", err)
			}
			ctx := r.Context()
			others, err := server.PeerTags(ctx, lc)
			return server.Tailnet{Login: w.UserProfile.LoginName, Others: others, Nodes: nodes(ctx)}, err
		}
	}

	go func() { // the trash's old ones removed, and what needs the owner's eye said in the log: now, and daily
		for ; ; time.Sleep(24 * time.Hour) {
			st.PurgeOld(time.Now())
			st.LogDamaged()
			nodes(context.Background())
		}
	}()
	log.Printf("app:   %s  (MCP: %s/mcp)", app.AppURL, app.AppURL)
	log.Printf("files: %s", app.FilesURL)
	// No WriteTimeout: videos stream for as long as they play.
	serve := func(ln net.Listener, h http.Handler) error {
		return (&http.Server{Handler: h, ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 2 * time.Minute}).Serve(ln)
	}
	go func() { log.Fatal(serve(filesLn, app.FilesHandler())) }()
	if shortLn != nil {
		go func() { log.Fatal(serve(shortLn, toApp(app.AppURL))) }()
	}
	app.Share.Resume() // in the background; the app doesn't wait for it
	log.Fatal(serve(appLn, app.Handler(app.MCPHandler())))
}

type whoIser interface {
	WhoIs(context.Context, string) (*apitype.WhoIsResponse, error)
}

// botOf reads a WhoIs answer: the device's stable id (it outlives renames), and whether it is a bot, a tagged
// device (Grok Bot joins as tag:grokbot). No answer counts as a bot: a failed lookup never opens more.
func botOf(w *apitype.WhoIsResponse) (id string, bot bool) {
	if w == nil || w.Node == nil {
		return "", true
	}
	return string(w.Node.StableID), w.Node.IsTagged()
}

// isOwnerOf says whether the device behind a request (WhoIs) is the owner's. A tagged device never is (bots are
// tagged, and every tagged device shares one placeholder user). Untagged, this node is the user's who logged it
// in, and so are their devices. Tagged (kept from the owner's other devices), it belongs to no user: the tailnet
// policy grants the owner server.OwnerCap.
func isOwnerOf(w *apitype.WhoIsResponse, self *ipnstate.PeerStatus) bool {
	if w == nil || w.Node == nil || w.Node.IsTagged() || self == nil {
		return false
	}
	if self.Tags != nil && self.Tags.Len() > 0 {
		return w.CapMap.HasCapability(server.OwnerCap)
	}
	return self.UserID != 0 && w.Node.User == self.UserID
}

// toApp sends any request to the same path at the app's own address (its https name)
func toApp(appURL string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, appURL+r.URL.RequestURI(), http.StatusFound)
	})
}

// listenTailnet joins the tailnet as its own node and listens on :443 with a
// Tailscale-issued certificate (requires MagicDNS + HTTPS enabled for the tailnet).
// First run prints a login URL unless TS_AUTHKEY is set. A node once tagged asks for its tags again.
func listenTailnet(name, stateDir string) (net.Listener, string, *tsnet.Server) {
	dir := filepath.Join(stateDir, name)
	s := &tsnet.Server{Hostname: name, Dir: dir, AdvertiseTags: server.SavedTags(dir)}
	if _, err := s.Up(context.Background()); err != nil {
		if len(s.AdvertiseTags) > 0 { // e.g. the policy has no tagOwners for them any more
			log.Fatalf("%s: %v (it asks for its tags %v: to join untagged, delete artitail-tags in its state folder)", name, err, s.AdvertiseTags)
		}
		log.Fatalf("%s: %v", name, err)
	}
	if lc, err := s.LocalClient(); err == nil {
		server.NodeStatus(context.Background(), name, server.AppTag, dir, lc) // records its tags, says if they're gone
	}
	doms := s.CertDomains()
	if len(doms) == 0 {
		log.Fatalf("%s: no cert domain; enable MagicDNS and HTTPS certificates in the tailnet admin console", name)
	}
	return must(s.ListenTLS("tcp", ":443")), "https://" + doms[0], s
}

func must[T any](v T, err error) T {
	if err != nil {
		log.Fatal(err)
	}
	return v
}

// lockDir makes sure no other artitail uses dir: two would clear each other's uploads and overwrite each
// other's lists of share links. dir is made this user's only (files written before were readable by all).
func lockDir(dir string) (*os.File, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	if err := os.Chmod(dir, 0o700); err != nil { // e.g. a -data folder of another user's: it ran before, so it runs
		log.Printf("data folder: %v", err)
	}
	f, err := os.OpenFile(filepath.Join(dir, ".lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		f.Close()
		return nil, fmt.Errorf("another artitail is using %s (-data sets another folder)", dir)
	}
	return f, nil
}
