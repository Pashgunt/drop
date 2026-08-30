package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestLoad_CreatesDefaultIfMissing(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "cfg.json")

	cfg, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.DownloadDir == "" || cfg.DeviceName == "" {
		t.Errorf("defaults not applied: %+v", cfg)
	}
	if _, err := os.Stat(path); err != nil {
		t.Errorf("config file not bootstrapped: %v", err)
	}
}

func TestLoad_ExistingFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "cfg.json")
	raw := `{"download_dir":"/tmp/dl","device_name":"phone","port":9999}`
	if err := os.WriteFile(path, []byte(raw), 0o644); err != nil {
		t.Fatal(err)
	}

	cfg, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.DownloadDir != "/tmp/dl" || cfg.DeviceName != "phone" || cfg.Port != 9999 {
		t.Errorf("bad load: %+v", cfg)
	}
}

func TestSet_ValidAndInvalid(t *testing.T) {
	cfg := Default()
	cfg.path = filepath.Join(t.TempDir(), "cfg.json")

	if err := cfg.Set("device_name", "laptop"); err != nil {
		t.Fatal(err)
	}
	if cfg.DeviceName != "laptop" {
		t.Errorf("device_name = %s", cfg.DeviceName)
	}

	if err := cfg.Set("port", "8080"); err != nil {
		t.Fatal(err)
	}
	if cfg.Port != 8080 {
		t.Errorf("port = %d", cfg.Port)
	}

	if err := cfg.Set("port", "notanumber"); err == nil {
		t.Error("expected error for bad port")
	}
	if err := cfg.Set("port", "99999"); err == nil {
		t.Error("expected error for out-of-range port")
	}
	if err := cfg.Set("download_dir", ""); err == nil {
		t.Error("expected error for empty download_dir")
	}
	if err := cfg.Set("unknown_key", "x"); err == nil {
		t.Error("expected error for unknown key")
	}
}

func TestSaveAndReload(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "cfg.json")
	cfg, _ := Load(path)
	_ = cfg.Set("device_name", "roundtrip")
	if err := cfg.Save(); err != nil {
		t.Fatal(err)
	}

	cfg2, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg2.DeviceName != "roundtrip" {
		t.Errorf("device_name after reload = %s", cfg2.DeviceName)
	}

	b, _ := os.ReadFile(path)
	m := map[string]any{}
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatalf("saved config is not valid JSON: %v", err)
	}
}

func TestExpandDownloadDir(t *testing.T) {
	home, _ := os.UserHomeDir()
	cfg := &Config{DownloadDir: "~/Documents/ldrop"}
	got := cfg.ExpandDownloadDir()
	if got != filepath.Join(home, "Documents", "ldrop") {
		t.Errorf("expand: %s", got)
	}

	cfg.DownloadDir = "/absolute/path"
	if cfg.ExpandDownloadDir() != "/absolute/path" {
		t.Errorf("absolute path modified")
	}
}
