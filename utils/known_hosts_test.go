package utils

import (
	"path/filepath"
	"testing"
)

func TestKnownHosts_FirstUseAndTrust(t *testing.T) {
	path := filepath.Join(t.TempDir(), "known_hosts.json")
	k := LoadKnownHosts(path)

	if k.Get("alice") != "" {
		t.Error("expected empty for missing device")
	}
	if k.Trust("alice", "aaa") != "" {
		t.Error("first-time should return \"\" (new)")
	}

	if err := k.Set("alice", "aaa"); err != nil {
		t.Fatal(err)
	}
	if k.Trust("alice", "aaa") != "known" {
		t.Error("expected known after Set")
	}
	if k.Trust("alice", "bbb") != "changed" {
		t.Error("expected changed on mismatch")
	}
}

func TestKnownHosts_Persistence(t *testing.T) {
	path := filepath.Join(t.TempDir(), "known_hosts.json")
	k1 := LoadKnownHosts(path)
	_ = k1.Set("bob", "fingerprint-x")

	k2 := LoadKnownHosts(path)
	if k2.Get("bob") != "fingerprint-x" {
		t.Errorf("persisted lookup failed: %q", k2.Get("bob"))
	}
}
