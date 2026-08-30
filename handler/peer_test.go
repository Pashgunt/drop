package handler

import (
	"bytes"
	"ldrop/utils"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestHandleAckAndDone(t *testing.T) {
	peer := utils.NewPeer()
	h := NewPeerHandler(peer)

	req := httptest.NewRequest(http.MethodPost, "/ack", strings.NewReader(`{"name":"alice"}`))
	w := httptest.NewRecorder()
	h.HandleAck(w, req)
	if w.Code != http.StatusCreated {
		t.Fatalf("ack code = %d", w.Code)
	}

	select {
	case <-peer.Started():
	default:
		t.Fatal("Started() not closed after Ack")
	}

	req = httptest.NewRequest(http.MethodPost, "/done", strings.NewReader(`{"name":"alice"}`))
	w = httptest.NewRecorder()
	h.HandleDone(w, req)
	if w.Code != http.StatusNoContent {
		t.Fatalf("done code = %d", w.Code)
	}
}

func TestHandleAck_MethodCheck(t *testing.T) {
	h := NewPeerHandler(utils.NewPeer())
	req := httptest.NewRequest(http.MethodGet, "/ack", nil)
	w := httptest.NewRecorder()
	h.HandleAck(w, req)
	if w.Code != http.StatusMethodNotAllowed {
		t.Errorf("code = %d, want 405", w.Code)
	}
}

func TestHandleAck_MissingName(t *testing.T) {
	h := NewPeerHandler(utils.NewPeer())
	req := httptest.NewRequest(http.MethodPost, "/ack", bytes.NewBufferString(`{}`))
	w := httptest.NewRecorder()
	h.HandleAck(w, req)
	if w.Code != http.StatusBadRequest {
		t.Errorf("code = %d, want 400", w.Code)
	}
}
