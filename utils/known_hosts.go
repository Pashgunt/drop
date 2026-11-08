package utils

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
)

type KnownHosts struct {
	path  string
	mu    sync.Mutex
	hosts map[string][]string
}

func LoadKnownHosts(path string) *KnownHosts {
	k := &KnownHosts{path: path, hosts: make(map[string][]string)}
	b, err := os.ReadFile(path)
	if err != nil {
		return k
	}

	// New format: {name: ["fp", ...]}.
	if err := json.Unmarshal(b, &k.hosts); err == nil {
		return k
	}
	// Legacy format: {name: "fp"}.
	legacy := map[string]string{}
	if err := json.Unmarshal(b, &legacy); err == nil {
		for name, fp := range legacy {
			if fp != "" {
				k.hosts[name] = []string{fp}
			}
		}
	}
	return k
}

// Get returns the most recently trusted fingerprint for a name, or "".
func (k *KnownHosts) Get(deviceName string) string {
	k.mu.Lock()
	defer k.mu.Unlock()
	list := k.hosts[deviceName]
	if len(list) == 0 {
		return ""
	}
	return list[len(list)-1]
}

// All returns every fingerprint ever accepted under a name.
func (k *KnownHosts) All(deviceName string) []string {
	k.mu.Lock()
	defer k.mu.Unlock()
	list := k.hosts[deviceName]
	if len(list) == 0 {
		return nil
	}
	out := make([]string, len(list))
	copy(out, list)
	return out
}

func (k *KnownHosts) Trust(deviceName, fingerprint string) string {
	if fingerprint == "" {
		return ""
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	list := k.hosts[deviceName]
	if len(list) == 0 {
		return ""
	}
	for _, fp := range list {
		if fp == fingerprint {
			return "known"
		}
	}
	return "changed"
}

// Set appends a fingerprint under deviceName. Empty fingerprint clears
// all entries for the name (used by "forget").
func (k *KnownHosts) Set(deviceName, fingerprint string) error {
	k.mu.Lock()
	if fingerprint == "" {
		delete(k.hosts, deviceName)
	} else {
		list := k.hosts[deviceName]
		seen := false
		for _, fp := range list {
			if fp == fingerprint {
				seen = true
				break
			}
		}
		if !seen {
			list = append(list, fingerprint)
		}
		k.hosts[deviceName] = list
	}
	b, err := json.MarshalIndent(k.hosts, "", "  ")
	k.mu.Unlock()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(k.path), 0o700); err != nil {
		return err
	}
	return os.WriteFile(k.path, b, 0o600)
}
