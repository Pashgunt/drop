package app

import (
	"ldrop/dto"
	"testing"
)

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
