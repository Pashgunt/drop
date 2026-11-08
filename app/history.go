package app

import (
	"encoding/json"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"time"
)

type Direction string

const (
	DirIn  Direction = "in"
	DirOut Direction = "out"
)

type HistoryEntry struct {
	ID        string    `json:"id"`
	Direction Direction `json:"direction"`
	Peer      string    `json:"peer"`
	Name      string    `json:"name"`
	Items     int       `json:"items"`
	Bytes     int64     `json:"bytes"`
	Status    string    `json:"status"`
	Path      string    `json:"path"`
	StartedAt time.Time `json:"started_at"`
	EndedAt   time.Time `json:"ended_at"`
}

type History struct {
	mu      sync.Mutex
	entries []HistoryEntry
	limit   int
	path    string
}

// NewHistory loads prior entries from path (if path != ""). A missing
// or malformed file is treated as empty — not fatal — so that a corrupt
// history never prevents ldrop from starting.
func NewHistory(limit int, path string) *History {
	h := &History{limit: limit, path: path}
	if path != "" {
		if b, err := os.ReadFile(path); err == nil {
			var loaded []HistoryEntry
			if err := json.Unmarshal(b, &loaded); err == nil {
				if len(loaded) > limit {
					loaded = loaded[len(loaded)-limit:]
				}
				h.entries = loaded
			} else {
				slog.Warn("history: ignoring malformed file", "path", path, "err", err)
			}
		}
	}
	return h
}

func (h *History) Append(e HistoryEntry) {
	if e.EndedAt.IsZero() {
		e.EndedAt = time.Now()
	}
	h.mu.Lock()
	h.entries = append(h.entries, e)
	if len(h.entries) > h.limit {
		h.entries = h.entries[len(h.entries)-h.limit:]
	}
	snapshot := make([]HistoryEntry, len(h.entries))
	copy(snapshot, h.entries)
	path := h.path
	h.mu.Unlock()

	if path == "" {
		return
	}
	if err := writeHistoryFile(path, snapshot); err != nil {
		slog.Warn("history: save failed", "path", path, "err", err)
	}
}

func (h *History) List() []HistoryEntry {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := make([]HistoryEntry, len(h.entries))
	for i, e := range h.entries {
		out[len(h.entries)-1-i] = e
	}
	return out
}

func writeHistoryFile(path string, entries []HistoryEntry) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	b, err := json.MarshalIndent(entries, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
