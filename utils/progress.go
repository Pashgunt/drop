package utils

import (
	"fmt"
	"io"
	"log/slog"
	"sync/atomic"
	"time"
)

const progressInterval = 2 * time.Second

var SilentMode = false

type Progress struct {
	label    string
	total    int64
	done     atomic.Int64
	lastMove atomic.Int64
	start    time.Time
	stopCh   chan struct{}
	doneCh   chan struct{}
}

func NewProgress(label string, total int64) *Progress {
	return &Progress{
		label:  label,
		total:  total,
		stopCh: make(chan struct{}),
		doneCh: make(chan struct{}),
	}
}

func (p *Progress) Add(n int64) {
	p.done.Add(n)
	p.lastMove.Store(time.Now().UnixNano())
}

func (p *Progress) Start() {
	p.start = time.Now()
	p.lastMove.Store(p.start.UnixNano())
	if SilentMode {
		close(p.doneCh)
		return
	}
	go func() {
		defer close(p.doneCh)
		ticker := time.NewTicker(progressInterval)
		defer ticker.Stop()
		for {
			select {
			case <-p.stopCh:
				return
			case <-ticker.C:
				p.log(false)
			}
		}
	}()
}

func (p *Progress) Stop() {
	select {
	case <-p.stopCh:
		return
	default:
	}
	close(p.stopCh)
	<-p.doneCh
	if !SilentMode {
		p.log(true)
	}
}

// LastMove returns the time of the last Add() call, or Start() if no
// bytes have moved yet.
func (p *Progress) LastMove() time.Time {
	ns := p.lastMove.Load()
	if ns == 0 {
		return p.start
	}
	return time.Unix(0, ns)
}

type Snapshot struct {
	Done    int64
	Total   int64
	Elapsed time.Duration
	Speed   float64
}

func (p *Progress) Snapshot() Snapshot {
	done := p.done.Load()
	elapsed := time.Since(p.start)
	if p.start.IsZero() {
		elapsed = 0
	}
	speed := 0.0
	if elapsed > 0 {
		speed = float64(done) / elapsed.Seconds()
	}
	return Snapshot{Done: done, Total: p.total, Elapsed: elapsed, Speed: speed}
}

func (p *Progress) Label() string { return p.label }

func (p *Progress) Reader(r io.Reader) io.Reader {
	return &progressReader{r: r, add: p.Add}
}

type progressReader struct {
	r   io.Reader
	add func(int64)
}

func (p *progressReader) Read(b []byte) (int, error) {
	n, err := p.r.Read(b)
	if n > 0 {
		p.add(int64(n))
	}
	return n, err
}

func (p *Progress) log(final bool) {
	done := p.done.Load()
	elapsed := time.Since(p.start)
	if elapsed <= 0 {
		elapsed = time.Millisecond
	}
	speed := float64(done) / elapsed.Seconds()

	state := "progress"
	if final {
		if p.total > 0 && done < p.total {
			state = "aborted"
		} else {
			state = "done"
		}
	}

	attrs := []any{
		"label", p.label,
		"state", state,
		"done", humanBytes(done),
		"speed", humanBytes(int64(speed)) + "/s",
	}
	if p.total > 0 {
		attrs = append(attrs,
			"total", humanBytes(p.total),
			"pct", fmt.Sprintf("%.0f%%", float64(done)/float64(p.total)*100),
		)
		if !final && speed > 0 && done < p.total {
			remaining := float64(p.total-done) / speed
			attrs = append(attrs, "eta", humanDuration(time.Duration(remaining*float64(time.Second))))
		}
	}
	if final {
		attrs = append(attrs, "elapsed", humanDuration(elapsed))
	}

	if final && state == "aborted" {
		slog.Warn("transfer", attrs...)
	} else {
		slog.Info("transfer", attrs...)
	}
}

func HumanBytes(b int64) string            { return humanBytes(b) }
func HumanDuration(d time.Duration) string { return humanDuration(d) }

func humanBytes(b int64) string {
	const unit = 1024
	if b < unit {
		return fmt.Sprintf("%d B", b)
	}
	div, exp := int64(unit), 0
	for n := b / unit; n >= unit; n /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %ciB", float64(b)/float64(div), "KMGTPE"[exp])
}

func humanDuration(d time.Duration) string {
	if d < time.Second {
		return "0s"
	}
	d = d.Round(time.Second)
	h := d / time.Hour
	d -= h * time.Hour
	m := d / time.Minute
	d -= m * time.Minute
	s := d / time.Second
	if h > 0 {
		return fmt.Sprintf("%dh%dm%ds", h, m, s)
	}
	if m > 0 {
		return fmt.Sprintf("%dm%ds", m, s)
	}
	return fmt.Sprintf("%ds", s)
}
