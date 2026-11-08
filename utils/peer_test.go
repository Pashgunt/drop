package utils

import (
	"errors"
	"testing"
	"time"
)

func TestPeer_StartedFiresOnFirstAdd(t *testing.T) {
	p := NewPeer()

	select {
	case <-p.Started():
		t.Fatal("Started should not fire before any Add")
	default:
	}

	if added, err := p.Add("a", "fp1"); !added || err != nil {
		t.Fatalf("first Add: added=%v err=%v", added, err)
	}
	select {
	case <-p.Started():
	case <-time.After(100 * time.Millisecond):
		t.Fatal("Started should fire after first Add")
	}

	if added, _ := p.Add("a", "fp1"); added {
		t.Error("duplicate Add returned true")
	}
}

func TestPeer_WaitAll(t *testing.T) {
	p := NewPeer()
	_, _ = p.Add("x", "fpx")
	_, _ = p.Add("y", "fpy")

	done := make(chan struct{})
	go func() {
		p.WaitAll()
		close(done)
	}()

	select {
	case <-done:
		t.Fatal("WaitAll returned while peers active")
	case <-time.After(20 * time.Millisecond):
	}

	p.Delete("x")
	p.Delete("y")

	select {
	case <-done:
	case <-time.After(100 * time.Millisecond):
		t.Fatal("WaitAll did not return after all Delete")
	}
}

func TestPeer_DeleteUnknownNoOp(t *testing.T) {
	p := NewPeer()
	p.Delete("ghost")
}

func TestPeer_RebindRejected(t *testing.T) {
	p := NewPeer()
	if _, err := p.Add("bob", "fpA"); err != nil {
		t.Fatalf("initial add: %v", err)
	}
	_, err := p.Add("bob", "fpB")
	if !errors.Is(err, ErrNameRebound) {
		t.Fatalf("expected ErrNameRebound, got %v", err)
	}
}
