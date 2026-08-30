package app

import (
	"testing"
	"time"
)

func TestHistory_AppendAndBound(t *testing.T) {
	h := NewHistory(3)
	for i := 0; i < 5; i++ {
		h.Append(HistoryEntry{ID: string(rune('a' + i)), Status: "ok"})
	}
	list := h.List()
	if len(list) != 3 {
		t.Fatalf("size = %d, want 3", len(list))
	}
	// Newest first.
	if list[0].ID != "e" || list[1].ID != "d" || list[2].ID != "c" {
		t.Errorf("order wrong: %+v", list)
	}
}

func TestHistory_EndedAtDefault(t *testing.T) {
	h := NewHistory(10)
	before := time.Now()
	h.Append(HistoryEntry{ID: "x"})
	after := time.Now()

	e := h.List()[0]
	if e.EndedAt.Before(before) || e.EndedAt.After(after) {
		t.Errorf("EndedAt not auto-set: %v", e.EndedAt)
	}
}
