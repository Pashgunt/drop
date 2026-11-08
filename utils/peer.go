package utils

import (
	"errors"
	"sync"
)

// ErrNameRebound is returned by Peer.Add when the same name is seen with
// a different fingerprint — likely an impersonation attempt.
var ErrNameRebound = errors.New("peer name bound to a different fingerprint")

type PeerInfo struct {
	Name        string
	Fingerprint string
}

type Peer struct {
	activePeers   map[string]PeerInfo
	wgActivePeers sync.WaitGroup
	mu            sync.RWMutex
	started       chan struct{}
	startOnce     sync.Once
}

func NewPeer() *Peer {
	return &Peer{
		activePeers: make(map[string]PeerInfo),
		started:     make(chan struct{}),
	}
}

func (p *Peer) WaitAll() {
	p.wgActivePeers.Wait()
}

func (p *Peer) Started() <-chan struct{} {
	return p.started
}

// Add registers an active receiver. Returns (true, nil) on first
// registration, (false, nil) if the same {name, fingerprint} pair is
// re-added, or (false, ErrNameRebound) if the name was already seen
// with a different fingerprint.
func (p *Peer) Add(name, fingerprint string) (bool, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	if existing, ok := p.activePeers[name]; ok {
		if existing.Fingerprint != "" && fingerprint != "" && existing.Fingerprint != fingerprint {
			return false, ErrNameRebound
		}
		return false, nil
	}

	p.activePeers[name] = PeerInfo{Name: name, Fingerprint: fingerprint}
	p.wgActivePeers.Add(1)
	p.startOnce.Do(func() { close(p.started) })

	return true, nil
}

func (p *Peer) Delete(name string) {
	p.mu.Lock()
	defer p.mu.Unlock()

	if _, exists := p.activePeers[name]; !exists {
		return
	}

	delete(p.activePeers, name)
	p.wgActivePeers.Done()
}

func (p *Peer) List() []PeerInfo {
	p.mu.RLock()
	defer p.mu.RUnlock()
	out := make([]PeerInfo, 0, len(p.activePeers))
	for _, info := range p.activePeers {
		out = append(out, info)
	}
	return out
}
