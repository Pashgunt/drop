package app

import (
	"testing"
	"time"
)

func TestPeerTracker_SeeAndList(t *testing.T) {
	pt := NewPeerTracker(time.Second, "me")
	pt.See("alice", "alice.local.", 51100)
	pt.See("bob", "bob.local.", 51101)
	pt.See("alice", "alice.local.", 51100) // update

	list := pt.List()
	if len(list) != 2 {
		t.Fatalf("want 2 peers, got %d", len(list))
	}
	// Sorted by name.
	if list[0].DeviceName != "alice" || list[1].DeviceName != "bob" {
		t.Errorf("order: %+v", list)
	}
}

func TestPeerTracker_TTL(t *testing.T) {
	pt := NewPeerTracker(10*time.Millisecond, "")
	pt.See("stale", "h", 1)
	time.Sleep(30 * time.Millisecond)
	if got := pt.List(); len(got) != 0 {
		t.Errorf("expected TTL-eviction, got %+v", got)
	}
}
