package app

import (
	"context"
	"fmt"
	"ldrop/dto"
	"ldrop/utils"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/hashicorp/mdns"
)

type ActiveTransfer struct {
	ID           string
	Session      *dto.ShareSession
	Progress     *utils.Progress
	CurrentItem  string
	CurrentIndex int // 1-based
	cancel       context.CancelFunc
}

type Offer struct {
	ID          string
	Session     *dto.ShareSession
	Entry       *mdns.ServiceEntry
	From        string
	Fingerprint string // hex sha256 удалённого cert
	TrustStatus string // "" (new) | "known" | "changed"
	decided     atomic.Bool
	decision    chan bool
}

func (o *Offer) Decide(accept bool) bool {
	if !o.decided.CompareAndSwap(false, true) {
		return false
	}
	o.decision <- accept
	return true
}

func (o *Offer) Wait(ctx context.Context) (bool, error) {
	select {
	case ok := <-o.decision:
		return ok, nil
	case <-ctx.Done():
		return false, ctx.Err()
	}
}

type OfferManager struct {
	mu     sync.Mutex
	offers map[string]*Offer
	order  []string

	activeMu sync.Mutex
	active   map[string]*ActiveTransfer
}

func NewOfferManager() *OfferManager {
	return &OfferManager{
		offers: make(map[string]*Offer),
		active: make(map[string]*ActiveTransfer),
	}
}

func (m *OfferManager) StartActive(id string, session *dto.ShareSession, cancel context.CancelFunc) {
	m.activeMu.Lock()
	defer m.activeMu.Unlock()
	m.active[id] = &ActiveTransfer{ID: id, Session: session, cancel: cancel}
}

// SetProgress привязывает прогресс к активной передаче — TUI опрашивает его.
func (m *OfferManager) SetProgress(id string, p *utils.Progress) {
	m.activeMu.Lock()
	defer m.activeMu.Unlock()
	if a, ok := m.active[id]; ok {
		a.Progress = p
	}
}

func (m *OfferManager) SetCurrentItem(id, item string, index int) {
	m.activeMu.Lock()
	defer m.activeMu.Unlock()
	if a, ok := m.active[id]; ok {
		a.CurrentItem = item
		a.CurrentIndex = index
	}
}

func (m *OfferManager) EndActive(id string) {
	m.activeMu.Lock()
	defer m.activeMu.Unlock()
	delete(m.active, id)
}

func (m *OfferManager) ActiveList() []*ActiveTransfer {
	m.activeMu.Lock()
	defer m.activeMu.Unlock()
	out := make([]*ActiveTransfer, 0, len(m.active))
	for _, a := range m.active {
		out = append(out, a)
	}
	return out
}

func (m *OfferManager) CancelActive(idOrPrefix string) (string, bool) {
	m.activeMu.Lock()
	if a, ok := m.active[idOrPrefix]; ok {
		m.activeMu.Unlock()
		a.cancel()
		return a.ID, true
	}
	var match *ActiveTransfer
	for id, a := range m.active {
		if strings.HasPrefix(id, idOrPrefix) {
			if match != nil {
				m.activeMu.Unlock()
				return "", false
			}
			match = a
		}
	}
	m.activeMu.Unlock()
	if match == nil {
		return "", false
	}
	match.cancel()
	return match.ID, true
}

func (m *OfferManager) Add(session *dto.ShareSession, entry *mdns.ServiceEntry, from, fingerprint, trust string) *Offer {
	m.mu.Lock()
	defer m.mu.Unlock()

	base := shortID(session.SessionID)
	id := base
	for n := 1; ; n++ {
		if _, exists := m.offers[id]; !exists {
			break
		}
		id = fmt.Sprintf("%s-%d", base, n)
	}

	o := &Offer{
		ID:          id,
		Session:     session,
		Entry:       entry,
		From:        from,
		Fingerprint: fingerprint,
		TrustStatus: trust,
		decision:    make(chan bool, 1),
	}
	m.offers[id] = o
	m.order = append(m.order, id)
	return o
}

func (m *OfferManager) Remove(id string) {
	m.mu.Lock()
	defer m.mu.Unlock()

	delete(m.offers, id)
	for i, x := range m.order {
		if x == id {
			m.order = append(m.order[:i], m.order[i+1:]...)
			break
		}
	}
}

func (m *OfferManager) List() []*Offer {
	m.mu.Lock()
	defer m.mu.Unlock()

	out := make([]*Offer, 0, len(m.order))
	for _, id := range m.order {
		out = append(out, m.offers[id])
	}
	return out
}

func (m *OfferManager) Find(id string) (*Offer, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if o, ok := m.offers[id]; ok {
		return o, true
	}
	var match *Offer
	for oid, o := range m.offers {
		if strings.HasPrefix(oid, id) {
			if match != nil {
				return nil, false
			}
			match = o
		}
	}
	return match, match != nil
}

func shortID(s string) string {
	if len(s) > 8 {
		return s[:8]
	}
	return s
}
