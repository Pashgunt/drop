package utils

import (
	"bytes"
	"io"
	"strings"
	"testing"
	"time"
)

func TestProgress_AddCounter(t *testing.T) {
	p := NewProgress("t", 100)
	p.Add(30)
	p.Add(45)
	if got := p.done.Load(); got != 75 {
		t.Errorf("done = %d, want 75", got)
	}
}

func TestProgress_ReaderTracksBytes(t *testing.T) {
	src := strings.NewReader("hello world")
	p := NewProgress("t", int64(src.Len()))
	pr := p.Reader(src)

	var out bytes.Buffer
	n, err := io.Copy(&out, pr)
	if err != nil {
		t.Fatal(err)
	}
	if n != int64(out.Len()) {
		t.Errorf("copy count %d != buf len %d", n, out.Len())
	}
	if p.done.Load() != n {
		t.Errorf("progress %d != copied %d", p.done.Load(), n)
	}
	if out.String() != "hello world" {
		t.Errorf("data mismatch: %q", out.String())
	}
}

func TestHumanBytes(t *testing.T) {
	cases := []struct {
		in   int64
		want string
	}{
		{0, "0 B"},
		{500, "500 B"},
		{1024, "1.0 KiB"},
		{1536, "1.5 KiB"},
		{1 << 20, "1.0 MiB"},
		{1 << 30, "1.0 GiB"},
	}
	for _, c := range cases {
		if got := humanBytes(c.in); got != c.want {
			t.Errorf("humanBytes(%d) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestHumanDuration(t *testing.T) {
	cases := []struct {
		s    int
		want string
	}{
		{0, "0s"},
		{45, "45s"},
		{90, "1m30s"},
		{3661, "1h1m1s"},
	}
	for _, c := range cases {
		d := time.Duration(c.s) * time.Second
		if got := humanDuration(d); got != c.want {
			t.Errorf("humanDuration(%ds) = %q, want %q", c.s, got, c.want)
		}
	}
}
