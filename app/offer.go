package app

import (
	"context"
	"fmt"
	"ldrop/dto"
	"ldrop/utils"
	"sync"
	"sync/atomic"

	"github.com/hashicorp/mdns"
)

type ActiveTransfer struct {
	ID           string
	Session      *dto.ShareSession
	Progress     *utils.Progress
	CurrentItem  string
	CurrentIndex int
	cancel       context.CancelFunc
}

type Offer struct {
	ID          string
	Session     *dto.ShareSession
	Entry       *mdns.ServiceEntry
	From        string
	Fingerprint string
	TrustStatus string
	// SAS is a short-auth-string derived from (ownFP, peerFP). The user
	// verifies it matches the sender-side display before trusting a
	// first-contact offer.
	SAS      string
	decided  atomic.Bool
	decision chan bool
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
	ids := make([]string, 0, len(m.active))
	for id := range m.active {
		ids = append(ids, id)
	}
	m.activeMu.Unlock()

	id, ok := utils.MatchByPrefix(idOrPrefix, func() []string { return ids })
	if !ok {
		return "", false
	}
	m.activeMu.Lock()
	a, found := m.active[id]
	m.activeMu.Unlock()
	if !found {
		return "", false
	}
	a.cancel()
	return a.ID, true
}

func (m *OfferManager) Add(session *dto.ShareSession, entry *mdns.ServiceEntry, from, fingerprint, trust, sas string) *Offer {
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
		SAS:         sas,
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

	ids := make([]string, 0, len(m.offers))
	for oid := range m.offers {
		ids = append(ids, oid)
	}
	match, ok := utils.MatchByPrefix(id, func() []string { return ids })
	if !ok {
		return nil, false
	}
	o, found := m.offers[match]
	return o, found
}

func shortID(s string) string {
	if len(s) > 12 {
		return s[:12]
	}
	return s
}
