package main

import (
	"context"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/minhducnguyen189/dctri/internal/httpapi"
)

// gate passes requests to the running app. While it is closed, during a
// restore or an update, API requests get 503; the UI's files are still served.
type gate struct {
	mu      sync.Mutex
	handler http.Handler
	closed  bool
	refuse  func(http.ResponseWriter) // the answer while closed
	active  map[*passing]struct{}
	left    chan struct{} // buffered(1): "a request ended"
}

// passing is one API request inside the gate.
type passing struct{ cancel context.CancelFunc }

type passingKey struct{}

func newGate() *gate {
	return &gate{active: map[*passing]struct{}{}, left: make(chan struct{}, 1)}
}

func (g *gate) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	g.mu.Lock()
	h := g.handler
	if !strings.HasPrefix(r.URL.Path, "/api/") {
		g.mu.Unlock()
		h.ServeHTTP(w, r)
		return
	}
	if g.closed {
		refuse := g.refuse
		g.mu.Unlock()
		refuse(w)
		return
	}
	ctx, cancel := context.WithCancel(r.Context())
	p := &passing{cancel: cancel}
	g.active[p] = struct{}{}
	g.mu.Unlock()

	defer func() {
		cancel()
		g.mu.Lock()
		delete(g.active, p)
		g.mu.Unlock()
		select {
		case g.left <- struct{}{}:
		default:
		}
	}()
	h.ServeHTTP(w, r.WithContext(context.WithValue(ctx, passingKey{}, p)))
}

// close refuses new API requests, as during a restore. It returns false when
// it already was closed.
func (g *gate) close() bool { return g.closeWith(httpapi.WriteRestoring) }

// closeWith is close with another answer.
func (g *gate) closeWith(refuse func(http.ResponseWriter)) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.closed {
		return false
	}
	g.closed, g.refuse = true, refuse
	return true
}

// open passes requests to h from now on.
func (g *gate) open(h http.Handler) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.handler, g.closed = h, false
}

// drain waits up to grace for the requests in progress, other than the one ctx
// belongs to, then cancels them and waits up to grace/2 more. A request that
// is stuck even then loses its database, which it reports as an error.
func (g *gate) drain(ctx context.Context, grace time.Duration) {
	self, _ := ctx.Value(passingKey{}).(*passing)
	if g.waitFor(self, grace) {
		return
	}
	g.mu.Lock()
	for p := range g.active {
		if p != self {
			p.cancel()
		}
	}
	g.mu.Unlock()
	g.waitFor(self, grace/2)
}

func (g *gate) waitFor(self *passing, limit time.Duration) bool {
	timeout := time.NewTimer(limit)
	defer timeout.Stop()
	for {
		g.mu.Lock()
		others := len(g.active)
		if _, ok := g.active[self]; ok {
			others--
		}
		g.mu.Unlock()
		if others == 0 {
			return true
		}
		select {
		case <-g.left:
		case <-timeout.C:
			return false
		}
	}
}
