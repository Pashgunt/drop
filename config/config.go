package config

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

type Config struct {
	DownloadDir string `json:"download_dir"`
	DeviceName  string `json:"device_name"`
	Port        int    `json:"port"`

	path string
}

func Default() *Config {
	home, _ := os.UserHomeDir()
	downloadDir := filepath.Join(home, "Downloads", "ldrop")
	hostname, _ := os.Hostname()
	if hostname == "" {
		hostname = "ldrop"
	}
	return &Config{
		DownloadDir: downloadDir,
		DeviceName:  hostname,
		Port:        0,
	}
}

// DefaultPath returns the OS-specific location of the config file:
//   - macOS: ~/Library/Application Support/ldrop/config.json
//   - Linux: $XDG_CONFIG_HOME/ldrop/config.json (or ~/.config/ldrop/config.json)
//   - Windows: %AppData%/ldrop/config.json
func DefaultPath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("resolve config dir: %w", err)
	}
	return filepath.Join(dir, "ldrop", "config.json"), nil
}

// Load reads the config file at path (or DefaultPath if empty). If the
// file is missing it is created with defaults so the user always has a
// concrete file to edit.
func Load(path string) (*Config, error) {
	if path == "" {
		p, err := DefaultPath()
		if err != nil {
			return nil, err
		}
		path = p
	}

	b, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		cfg := Default()
		cfg.path = path
		if err := cfg.Save(); err != nil {
			return nil, fmt.Errorf("bootstrap config: %w", err)
		}
		return cfg, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read config: %w", err)
	}

	cfg := Default()
	if err := json.Unmarshal(b, cfg); err != nil {
		return nil, fmt.Errorf("parse config: %w", err)
	}
	cfg.path = path

	return cfg, nil
}

func (c *Config) Save() error {
	if c.path == "" {
		return fmt.Errorf("config has no path")
	}
	if err := os.MkdirAll(filepath.Dir(c.path), 0o755); err != nil {
		return fmt.Errorf("create config dir: %w", err)
	}
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal config: %w", err)
	}
	if err := os.WriteFile(c.path, b, 0o644); err != nil {
		return fmt.Errorf("write config: %w", err)
	}
	return nil
}

func (c *Config) Path() string {
	return c.path
}

// ExpandDownloadDir returns DownloadDir with a leading ~ expanded to
// the user's home directory.
func (c *Config) ExpandDownloadDir() string {
	return expandHome(c.DownloadDir)
}

// Set updates a single field by key. Returns an error for unknown keys
// or invalid values.
func (c *Config) Set(key, value string) error {
	switch key {
	case "download_dir":
		if value == "" {
			return fmt.Errorf("download_dir cannot be empty")
		}
		c.DownloadDir = value
	case "device_name":
		if value == "" {
			return fmt.Errorf("device_name cannot be empty")
		}
		c.DeviceName = value
	case "port":
		var p int
		if _, err := fmt.Sscanf(value, "%d", &p); err != nil {
			return fmt.Errorf("port must be an integer: %w", err)
		}
		if p < 0 || p > 65535 {
			return fmt.Errorf("port out of range")
		}
		c.Port = p
	default:
		return fmt.Errorf("unknown key %q (known: download_dir, device_name, port)", key)
	}
	return nil
}

func (c *Config) String() string {
	return fmt.Sprintf(
		"path:         %s\ndownload_dir: %s\ndevice_name:  %s\nport:         %d",
		c.path, c.DownloadDir, c.DeviceName, c.Port,
	)
}

func expandHome(p string) string {
	if !strings.HasPrefix(p, "~") {
		return p
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return p
	}
	if p == "~" {
		return home
	}
	if strings.HasPrefix(p, "~/") {
		return filepath.Join(home, p[2:])
	}
	return p
}
