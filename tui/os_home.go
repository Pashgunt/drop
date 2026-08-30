package tui

import (
	"os"
	"path/filepath"
	"strings"
)

func userHomeOS() (string, error) {
	return os.UserHomeDir()
}

func osStat(p string) (os.FileInfo, error) {
	return os.Stat(p)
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
