package utils

import (
	"sync"
	"time"
)

// TTLSet is a concurrent set where entries expire after ttl. Add returns
// true if the key is new (or was present but already expired).
type TTLSet struct {
	mu  sync.Mutex
	m   map[string]time.Time
	ttl time.Duration
	now func() time.Time
}

func NewTTLSet(ttl time.Duration) *TTLSet {
	return &TTLSet{m: make(map[string]time.Time), ttl: ttl, now: time.Now}
}

func (s *TTLSet) Add(key string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()

	now := s.now()
	s.sweepLocked(now)

	if t, ok := s.m[key]; ok && now.Sub(t) < s.ttl {
		return false
	}
	s.m[key] = now
	return true
}

func (s *TTLSet) Delete(key string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.m, key)
}

// sweepLocked purges expired entries. Caller holds s.mu.
func (s *TTLSet) sweepLocked(now time.Time) {
	for k, t := range s.m {
		if now.Sub(t) >= s.ttl {
			delete(s.m, k)
		}
	}
}
