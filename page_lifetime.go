package main

import (
	"fmt"
	"net/http"
	"sync"
	"time"
)

// The live browser stream owns the GUI lifetime. API-only/headless use never
// starts the exit countdown. A short grace period permits page refreshes and
// EventSource reconnects; another open tab cancels the pending exit.
type pageLifetime struct {
	mu         sync.Mutex
	active     int
	generation uint64
	stopped    bool
	timer      *time.Timer
	grace      time.Duration
	exit       func()
}

func newPageLifetime(grace time.Duration, exit func()) *pageLifetime {
	return &pageLifetime{grace: grace, exit: exit}
}

func (p *pageLifetime) attach() (func(), bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.stopped {
		return nil, false
	}
	p.generation++
	if p.timer != nil {
		p.timer.Stop()
		p.timer = nil
	}
	p.active++
	var once sync.Once
	return func() { once.Do(p.detach) }, true
}

func (p *pageLifetime) detach() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.active <= 0 || p.stopped {
		return
	}
	p.active--
	if p.active != 0 {
		return
	}
	p.generation++
	generation := p.generation
	p.timer = time.AfterFunc(p.grace, func() {
		p.mu.Lock()
		if p.stopped || p.active != 0 || p.generation != generation {
			p.mu.Unlock()
			return
		}
		p.stopped = true
		p.mu.Unlock()
		p.exit()
	})
}

func (a *app) handlePageConnection(w http.ResponseWriter, r *http.Request) {
	if a.pages == nil {
		http.Error(w, "Page lifetime is not enabled", http.StatusServiceUnavailable)
		return
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "Streaming is not supported", http.StatusInternalServerError)
		return
	}
	detach, ok := a.pages.attach()
	if !ok {
		http.Error(w, "Application is closing", http.StatusServiceUnavailable)
		return
	}
	defer detach()
	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	if _, e := fmt.Fprint(w, "retry: 1000\nevent: connected\ndata: alive\n\n"); e != nil {
		return
	}
	flusher.Flush()
	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-ticker.C:
			if _, e := fmt.Fprint(w, ": keepalive\n\n"); e != nil {
				return
			}
			flusher.Flush()
		}
	}
}
