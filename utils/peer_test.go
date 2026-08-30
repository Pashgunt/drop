package utils

import (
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

	p.Add("a")
	select {
	case <-p.Started():
	case <-time.After(100 * time.Millisecond):
		t.Fatal("Started should fire after first Add")
	}

	if p.Add("a") {
		t.Error("duplicate Add returned true")
	}
}

func TestPeer_WaitAll(t *testing.T) {
	p := NewPeer()
	p.Add("x")
	p.Add("y")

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
