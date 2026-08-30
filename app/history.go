package app

import (
	"sync"
	"time"
)

type Direction string

const (
	DirIn  Direction = "in"
	DirOut Direction = "out"
)

type HistoryEntry struct {
	ID        string
	Direction Direction
	Peer      string
	Name      string
	Items     int
	Bytes     int64
	Status    string // "ok" | "cancelled" | "failed" | "rejected"
	Path      string // download destination (in) or source dir (out)
	StartedAt time.Time
	EndedAt   time.Time
}

// History — bounded ring по операциям приёма/раздачи.
type History struct {
	mu      sync.Mutex
	entries []HistoryEntry
	limit   int
}

func NewHistory(limit int) *History {
	return &History{limit: limit}
}

func (h *History) Append(e HistoryEntry) {
	if e.EndedAt.IsZero() {
		e.EndedAt = time.Now()
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.entries = append(h.entries, e)
	if len(h.entries) > h.limit {
		h.entries = h.entries[len(h.entries)-h.limit:]
	}
}

// List возвращает entries в обратном хронологическом порядке (свежие сверху).
func (h *History) List() []HistoryEntry {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := make([]HistoryEntry, len(h.entries))
	for i, e := range h.entries {
		out[len(h.entries)-1-i] = e
	}
	return out
}
