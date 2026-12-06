// ArtiTail stores agent-made artifacts and serves them on your tailnet.
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"mime"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"tailscale.com/client/tailscale/apitype"
	"tailscale.com/tsnet"
)

var version = "dev" // set by -ldflags "-X main.version=..."

func init() {
	// Not in Go's builtin table; without them, hosts lacking a system MIME DB serve octet-stream (nosniff => won't play/render).
	for ext, typ := range map[string]string{".mov": "video/quicktime", ".m4v": "video/mp4", ".md": "text/markdown; charset=utf-8", ".markdown": "text/markdown; charset=utf-8"} {
		mime.AddExtensionType(ext, typ)
	}
}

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
		// Not NewStore: that clears .tmp, which the running service may be uploading into.
		// Reading alongside it is safe: it writes meta and versions with renames.
		if err := exportTo(&Store{dir: filepath.Clean(*dataDir)}, *export); err != nil {
			log.Fatal(err)
		}
		return
	}

	lock, err := lockDir(*dataDir)
	if err != nil {
		log.Fatal(err)
	}
	defer lock.Close() // held while running
	store, err := NewStore(*dataDir)
	if err != nil {
		log.Fatal(err)
	}
	if *importZip != "" {
		if err := importFrom(store, *importZip); err != nil {
			log.Fatal(err)
		}
		return
	}
	shares, err := loadShares(filepath.Join(*dataDir, ".shares.json"))
	if err != nil {
		log.Fatal(err)
	}
	store.deleted = shares.Forget
	app := &App{store: store, shares: shares, settings: &settingsFile{path: filepath.Join(*dataDir, ".settings.json")}}
	// claude's empty work folder: nowhere near the tsnet keys (it looks at parent folders for project files)
	cache, err := os.UserCacheDir()
	if err != nil {
		log.Fatal(err)
	}
	askDir := filepath.Join(cache, "artitail", "ask")
	if *dev {
		askDir += "-dev" // each run empties it: never the service's while it answers
	}
	app.ask = newAsker(*claude, askDir)
	go func() { // claude runs in a process group of its own: stop it with the service, which then exits as the signal would
		sig := make(chan os.Signal, 1)
		signal.Notify(sig, syscall.SIGTERM, syscall.SIGINT)
		s := <-sig
		app.ask.stopAll()
		signal.Reset()
		syscall.Kill(os.Getpid(), s.(syscall.Signal))
	}()
	app.share = &shareNode{settings: app.settings, handler: app.ShareHandler,
		listen: funnelListener(*hostname+"-share", filepath.Join(*stateDir, *hostname+"-share"))}

	var appLn, filesLn net.Listener
	if *dev {
		app.appURL, app.filesURL = "http://localhost:8080", "http://localhost:8081"
		appLn = must(net.Listen("tcp", "localhost:8080"))
		filesLn = must(net.Listen("tcp", "localhost:8081"))
		app.share.listen = devShareListener                  // localhost:8082
		app.owner = func(*http.Request) bool { return true } // localhost: only this Mac reaches it
	} else {
		// Two tailnet nodes = two origins, so artifact HTML can't touch the app.
		var appNode, filesNode *tsnet.Server
		appLn, app.appURL, appNode = listenTailnet(*hostname, *stateDir)
		filesLn, app.filesURL, filesNode = listenTailnet(*hostname+"-files", *stateDir)
		lc := must(appNode.LocalClient())
		app.who = func(r *http.Request) string {
			w, err := lc.WhoIs(r.Context(), r.RemoteAddr)
			if err != nil || w.Node == nil {
				return "unknown" // never fail an upload over attribution
			}
			// Device only: the login is often an email address, and responses reach agents' model providers.
			return w.Node.ComputedName
		}
		// The owner is the tailnet user this node belongs to (see isOwnerOf)
		app.owner = func(r *http.Request) bool {
			w, err := lc.WhoIs(r.Context(), r.RemoteAddr)
			if err != nil {
				return false
			}
			st, err := lc.StatusWithoutPeers(r.Context())
			return err == nil && isOwnerOf(w, st.Self)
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
		app.node, app.filesNode = nodeOf(lc), nodeOf(must(filesNode.LocalClient()))
	}

	log.Printf("app:   %s  (MCP: %s/mcp)", app.appURL, app.appURL)
	log.Printf("files: %s", app.filesURL)
	// No WriteTimeout: videos stream for as long as they play.
	serve := func(ln net.Listener, h http.Handler) error {
		return (&http.Server{Handler: h, ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 2 * time.Minute}).Serve(ln)
	}
	go func() { log.Fatal(serve(filesLn, app.FilesHandler())) }()
	app.share.Resume() // in the background; the app doesn't wait for it
	log.Fatal(serve(appLn, app.Handler(app.MCPHandler())))
}

type whoIser interface {
	WhoIs(context.Context, string) (*apitype.WhoIsResponse, error)
}

// listenTailnet joins the tailnet as its own node and listens on :443 with a
// Tailscale-issued certificate (requires MagicDNS + HTTPS enabled for the tailnet).
// First run prints a login URL unless TS_AUTHKEY is set.
func listenTailnet(name, stateDir string) (net.Listener, string, *tsnet.Server) {
	s := &tsnet.Server{Hostname: name, Dir: filepath.Join(stateDir, name)}
	if _, err := s.Up(context.Background()); err != nil {
		log.Fatalf("%s: %v", name, err)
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
