package app

import (
	"context"
	"ldrop/config"
	"ldrop/dto"
	"ldrop/handler"
	"ldrop/service"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Регрессия на "shared Peer": вторая Sender.Send завершала shutdown
// мгновенно, потому что peer.Started был уже закрыт от первой.
// Сейчас Peer создаётся на каждую Send — обе раздачи должны
// оставаться в List() без внешней отмены.
func TestSender_ConcurrentSendsStayActive(t *testing.T) {
	dir := t.TempDir()
	f1 := filepath.Join(dir, "a.bin")
	f2 := filepath.Join(dir, "b.bin")
	if err := os.WriteFile(f1, []byte("aaa"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(f2, []byte("bbb"), 0o644); err != nil {
		t.Fatal(err)
	}

	fs := service.NewFileService(dir)
	fh := handler.NewFileHandler(fs)
	cfg := &config.Config{DeviceName: "test-sender", Port: 0}

	sender := NewSender(fh, fs, cfg, nil, nil)

	sess1, err := dto.NewShareSession([]string{f1})
	if err != nil {
		t.Fatal(err)
	}
	sess2, err := dto.NewShareSession([]string{f2})
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	id1, err := sender.Send(ctx, sess1)
	if err != nil {
		t.Fatalf("send1: %v", err)
	}
	// Даём shutdown-циклу шанс сработать (в бажной версии — сработал бы сразу).
	time.Sleep(300 * time.Millisecond)
	if got := len(sender.List()); got < 1 {
		t.Fatalf("send1 [%s] пропал: active=%d", id1, got)
	}

	id2, err := sender.Send(ctx, sess2)
	if err != nil {
		t.Fatalf("send2: %v", err)
	}
	time.Sleep(300 * time.Millisecond)
	if got := len(sender.List()); got < 2 {
		t.Fatalf("send2 [%s] пропал: active=%d (регрессия shared Peer)", id2, got)
	}

	// Cleanup — обе раздачи должны корректно отменяться.
	if _, ok := sender.Cancel(id1); !ok {
		t.Errorf("cancel send1 не сработал")
	}
	if _, ok := sender.Cancel(id2); !ok {
		t.Errorf("cancel send2 не сработал")
	}
}

func TestSender_HasSession(t *testing.T) {
	s := &Sender{active: map[string]*ActiveSend{}}

	sess := &dto.ShareSession{SessionID: "aaaaaaaabbbbbbbb"}
	s.active["aaaaaaaa"] = &ActiveSend{ID: "aaaaaaaa", Session: sess, cancel: func() {}}

	if !s.HasSession("aaaaaaaabbbbbbbb") {
		t.Error("HasSession should find registered full sessionID")
	}
	if s.HasSession("nonexistent") {
		t.Error("HasSession should not match unrelated id")
	}
	// short id — не full session id, должен вернуть false
	if s.HasSession("aaaaaaaa") {
		t.Error("HasSession must match on full sessionID, not shortID")
	}
}
