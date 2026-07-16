package utils

import "sync"

type Peer struct {
	activePeers   map[string]struct{}
	wgActivePeers sync.WaitGroup
	mu            sync.RWMutex
}

func NewPeer() *Peer {
	return &Peer{
		activePeers: make(map[string]struct{}),
	}
}

func (p *Peer) WaitAll() {
	p.wgActivePeers.Wait()
}

func (p *Peer) Add(key string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()

	_, exists := p.activePeers[key]

	if exists {
		return false
	}

	p.activePeers[key] = struct{}{}
	p.wgActivePeers.Add(1)

	return true
}

func (p *Peer) Delete(key string) {
	p.mu.Lock()
	defer p.mu.Unlock()

	_, exists := p.activePeers[key]

	if !exists {
		return
	}

	delete(p.activePeers, key)
	p.wgActivePeers.Done()
}
