package server

import (
	"io"
	"net/http"
	"sync"
	"time"
)

// events tells the owner's open pages and app that a version was published, so that they read what they show
// again: a signal with nothing in it (what changed is read as ever, with the reader's own rights).
type events struct {
	mu   sync.Mutex
	subs map[chan struct{}]bool
}

const eventsMax = 32 // streams at once: each holds a connection

// A stream says it is there this often (or a phone's request would time out), and ends after eventsFor: the
// page or app opens another, so none is left to a page that went away unnoticed.
var eventsPing, eventsFor = 15 * time.Second, 5 * time.Minute

// Published hears of each version published: the open pages and app are told, and the owner's iPhones are
// sent a notification (Push), if set up.
func (a *App) Published(id string, v int, by string) {
	a.events.mu.Lock()
	for c := range a.events.subs {
		select {
		case c <- struct{}{}:
		default: // one is waiting to be read already
		}
	}
	a.events.mu.Unlock()
	if a.Push != nil {
		a.Push.Published(id, v, by)
	}
}

func (a *App) eventRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/events", a.ownerOnly(func(w http.ResponseWriter, r *http.Request) {
		c := make(chan struct{}, 1)
		c <- struct{}{} // read now: what was published while nothing listened
		a.events.mu.Lock()
		full := len(a.events.subs) >= eventsMax
		if !full {
			if a.events.subs == nil {
				a.events.subs = map[chan struct{}]bool{}
			}
			a.events.subs[c] = true
		}
		a.events.mu.Unlock()
		if full {
			http.Error(w, "too many streams", http.StatusServiceUnavailable)
			return
		}
		defer func() {
			a.events.mu.Lock()
			delete(a.events.subs, c)
			a.events.mu.Unlock()
		}()
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-store")
		rc := http.NewResponseController(w)
		ping := time.NewTicker(eventsPing)
		defer ping.Stop()
		end := time.After(eventsFor)
		for {
			select {
			case <-c:
				io.WriteString(w, "data: published\n\n")
			case <-ping.C:
				io.WriteString(w, ":\n\n")
			case <-end:
				return
			case <-r.Context().Done():
				return
			}
			if rc.Flush() != nil {
				return
			}
		}
	}))
}
