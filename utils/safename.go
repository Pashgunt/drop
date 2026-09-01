package utils

import (
	"path/filepath"
	"runtime"
	"strings"
)

var windowsReserved = map[string]struct{}{
	"CON": {}, "PRN": {}, "AUX": {}, "NUL": {},
	"COM1": {}, "COM2": {}, "COM3": {}, "COM4": {}, "COM5": {}, "COM6": {}, "COM7": {}, "COM8": {}, "COM9": {},
	"LPT1": {}, "LPT2": {}, "LPT3": {}, "LPT4": {}, "LPT5": {}, "LPT6": {}, "LPT7": {}, "LPT8": {}, "LPT9": {},
}

func SafeRelPath(name string) string {
	if runtime.GOOS != "windows" {
		return name
	}
	parts := strings.Split(filepath.ToSlash(name), "/")
	for i, p := range parts {
		parts[i] = sanitizeWindowsComponent(p)
	}
	return filepath.Join(parts...)
}

func sanitizeWindowsComponent(s string) string {
	if s == "" || s == "." || s == ".." {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		switch {
		case r < 0x20, r == '<', r == '>', r == ':', r == '"', r == '|', r == '?', r == '*', r == '\\', r == '/':
			b.WriteByte('_')
		default:
			b.WriteRune(r)
		}
	}
	out := strings.TrimRight(b.String(), " .")
	if out == "" {
		out = "_"
	}
	stem := out
	if i := strings.Index(out, "."); i >= 0 {
		stem = out[:i]
	}
	if _, bad := windowsReserved[strings.ToUpper(stem)]; bad {
		out = "_" + out
	}
	return out
}
