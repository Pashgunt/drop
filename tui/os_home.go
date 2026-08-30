package tui

import "os"

func userHomeOS() (string, error) {
	return os.UserHomeDir()
}
