package app

import (
	"sort"
	"sync"
	"time"
)

// Peer — устройство, чей mDNS-анонс мы недавно видели.
type Peer struct {
	DeviceName string
	Host       string
	Port       int
	LastSeen   time.Time
}

type PeerTracker struct {
	mu    sync.Mutex
	peers map[string]Peer // key: DeviceName
	ttl   time.Duration
	me    string // hint: our own device name (marked as "me" in TUI)
}

func NewPeerTracker(ttl time.Duration, me string) *PeerTracker {
	return &PeerTracker{peers: make(map[string]Peer), ttl: ttl, me: me}
}

func (t *PeerTracker) See(deviceName, host string, port int) {
	if deviceName == "" {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.peers[deviceName] = Peer{DeviceName: deviceName, Host: host, Port: port, LastSeen: time.Now()}
}

// List возвращает peers, отсортированные по имени; истекшие TTL — отбрасываются.
func (t *PeerTracker) List() []Peer {
	t.mu.Lock()
	defer t.mu.Unlock()
	out := make([]Peer, 0, len(t.peers))
	cutoff := time.Now().Add(-t.ttl)
	for name, p := range t.peers {
		if p.LastSeen.Before(cutoff) {
			delete(t.peers, name)
			continue
		}
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].DeviceName < out[j].DeviceName })
	return out
}

// Me возвращает имя нашего устройства (для TUI-пометки).
func (t *PeerTracker) Me() string { return t.me }
