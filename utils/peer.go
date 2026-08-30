package utils

import "sync"

type Peer struct {
	activePeers   map[string]struct{}
	wgActivePeers sync.WaitGroup
	mu            sync.RWMutex
	started       chan struct{}
	startOnce     sync.Once
}

func NewPeer() *Peer {
	return &Peer{
		activePeers: make(map[string]struct{}),
		started:     make(chan struct{}),
	}
}

func (p *Peer) WaitAll() {
	p.wgActivePeers.Wait()
}

// Started returns a channel closed on the first successful Add.
// Useful for waiting until at least one peer engages before treating
// WaitAll as "everyone finished".
func (p *Peer) Started() <-chan struct{} {
	return p.started
}

func (p *Peer) Add(key string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()

	if _, exists := p.activePeers[key]; exists {
		return false
	}

	p.activePeers[key] = struct{}{}
	p.wgActivePeers.Add(1)
	p.startOnce.Do(func() { close(p.started) })

	return true
}

func (p *Peer) Delete(key string) {
	p.mu.Lock()
	defer p.mu.Unlock()

	if _, exists := p.activePeers[key]; !exists {
		return
	}

	delete(p.activePeers, key)
	p.wgActivePeers.Done()
}
