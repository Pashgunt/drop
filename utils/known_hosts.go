package utils

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
)

// KnownHosts — TOFU-таблица: device_name → hex sha256 сертификата.
// Формат — простой JSON, лежит в config-каталоге.
type KnownHosts struct {
	path  string
	mu    sync.Mutex
	hosts map[string]string
}

func LoadKnownHosts(path string) *KnownHosts {
	k := &KnownHosts{path: path, hosts: make(map[string]string)}
	b, err := os.ReadFile(path)
	if err == nil {
		_ = json.Unmarshal(b, &k.hosts)
	}
	return k
}

func (k *KnownHosts) Get(deviceName string) string {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.hosts[deviceName]
}

// Trust возвращает статус сравнения:
//
//	"" — записи нет (первое подключение)
//	"known" — совпадает
//	"changed" — записан другой fingerprint
func (k *KnownHosts) Trust(deviceName, fingerprint string) string {
	if fingerprint == "" {
		return ""
	}
	existing := k.Get(deviceName)
	switch {
	case existing == "":
		return ""
	case existing == fingerprint:
		return "known"
	default:
		return "changed"
	}
}

func (k *KnownHosts) Set(deviceName, fingerprint string) error {
	k.mu.Lock()
	k.hosts[deviceName] = fingerprint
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
