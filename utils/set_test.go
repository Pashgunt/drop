package utils

import (
	"testing"
	"time"
)

func TestTTLSet_AddDelete(t *testing.T) {
	s := NewTTLSet(time.Hour)
	if !s.Add("a") {
		t.Error("first Add should return true")
	}
	if s.Add("a") {
		t.Error("second Add of same key should return false")
	}
	s.Delete("a")
	if !s.Add("a") {
		t.Error("Add after Delete should return true")
	}
}

func TestTTLSet_Expiry(t *testing.T) {
	now := time.Unix(0, 0)
	s := &TTLSet{m: make(map[string]time.Time), ttl: 10 * time.Second, now: func() time.Time { return now }}

	if !s.Add("a") {
		t.Fatal("initial Add should return true")
	}
	if s.Add("a") {
		t.Fatal("re-Add within TTL should return false")
	}

	now = now.Add(11 * time.Second) // past ttl
	if !s.Add("a") {
		t.Fatal("re-Add after TTL should return true")
	}
}

func TestTTLSet_Sweep(t *testing.T) {
	now := time.Unix(0, 0)
	s := &TTLSet{m: make(map[string]time.Time), ttl: 10 * time.Second, now: func() time.Time { return now }}

	s.Add("a")
	s.Add("b")
	now = now.Add(11 * time.Second)
	// This Add should trigger a sweep that drops "a" and "b" before storing "c".
	s.Add("c")
	if len(s.m) != 1 {
		t.Fatalf("expected 1 entry after sweep, got %d", len(s.m))
	}
}
