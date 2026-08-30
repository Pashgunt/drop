package tui

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
)

// LogHandler — slog.Handler, отправляющий записи в TUI-канал.
// В stdout ничего не пишет — TUI сам рисует лог.
type LogHandler struct {
	ch    chan<- string
	level slog.Level
}

func NewLogHandler(ch chan<- string, level slog.Level) *LogHandler {
	return &LogHandler{ch: ch, level: level}
}

func (h *LogHandler) Enabled(_ context.Context, lvl slog.Level) bool {
	return lvl >= h.level
}

func (h *LogHandler) Handle(_ context.Context, r slog.Record) error {
	var b strings.Builder
	switch {
	case r.Level >= slog.LevelError:
		b.WriteString("[ERR] ")
	case r.Level >= slog.LevelWarn:
		b.WriteString("[WRN] ")
	case r.Level >= slog.LevelDebug && r.Level < slog.LevelInfo:
		b.WriteString("[DBG] ")
	}
	b.WriteString(r.Message)
	r.Attrs(func(a slog.Attr) bool {
		b.WriteString(" ")
		b.WriteString(a.Key)
		b.WriteString("=")
		fmt.Fprint(&b, a.Value.Any())
		return true
	})
	select {
	case h.ch <- b.String():
	default:
	}
	return nil
}

func (h *LogHandler) WithAttrs([]slog.Attr) slog.Handler { return h }
func (h *LogHandler) WithGroup(string) slog.Handler      { return h }
