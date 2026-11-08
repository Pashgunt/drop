package config

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

type Config struct {
	DownloadDir     string `json:"download_dir"`
	DeviceName      string `json:"device_name"`
	Port            int    `json:"port"`
	AutoAcceptKnown bool   `json:"auto_accept_known"`
	StrictTOFU      bool   `json:"strict_tofu"`
	// AllowedOnly rejects any peer whose fingerprint is not already in
	// known_hosts (hard allow-list).
	AllowedOnly bool `json:"allowed_only"`
	Notify      bool `json:"notify"`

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
		DownloadDir:     downloadDir,
		DeviceName:      hostname,
		Port:            0,
		AutoAcceptKnown: false,
		StrictTOFU:      false,
		Notify:          true,
	}
}

func DefaultPath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("resolve config dir: %w", err)
	}
	return filepath.Join(dir, "ldrop", "config.json"), nil
}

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

func (c *Config) CertPath() string { return filepath.Join(filepath.Dir(c.path), "cert.pem") }
func (c *Config) KeyPath() string  { return filepath.Join(filepath.Dir(c.path), "key.pem") }
func (c *Config) KnownHostsPath() string {
	return filepath.Join(filepath.Dir(c.path), "known_hosts.json")
}

func (c *Config) HistoryPath() string {
	return filepath.Join(filepath.Dir(c.path), "history.json")
}

func (c *Config) ExpandDownloadDir() string {
	return expandHome(c.DownloadDir)
}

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
	case "auto_accept_known":
		v, err := strconv.ParseBool(value)
		if err != nil {
			return fmt.Errorf("auto_accept_known must be true/false: %w", err)
		}
		c.AutoAcceptKnown = v
	case "strict_tofu":
		v, err := strconv.ParseBool(value)
		if err != nil {
			return fmt.Errorf("strict_tofu must be true/false: %w", err)
		}
		c.StrictTOFU = v
	case "allowed_only":
		v, err := strconv.ParseBool(value)
		if err != nil {
			return fmt.Errorf("allowed_only must be true/false: %w", err)
		}
		c.AllowedOnly = v
	case "notify":
		v, err := strconv.ParseBool(value)
		if err != nil {
			return fmt.Errorf("notify must be true/false: %w", err)
		}
		c.Notify = v
	default:
		return fmt.Errorf("unknown key %q (known: download_dir, device_name, port, auto_accept_known, strict_tofu, allowed_only, notify)", key)
	}
	return nil
}

func (c *Config) String() string {
	return fmt.Sprintf(
		"path:              %s\ndownload_dir:      %s\ndevice_name:       %s\nport:              %d\nauto_accept_known: %t\nstrict_tofu:       %t\nallowed_only:      %t\nnotify:            %t",
		c.path, c.DownloadDir, c.DeviceName, c.Port, c.AutoAcceptKnown, c.StrictTOFU, c.AllowedOnly, c.Notify,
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
