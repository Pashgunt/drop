package handler

import (
	"encoding/json"
	"ldrop/dto"
	"ldrop/utils"
	"net/http"
)

type PeerHandler struct {
	peer *utils.Peer
}

func NewPeerHandler(peer *utils.Peer) *PeerHandler {
	return &PeerHandler{peer: peer}
}

func (h *PeerHandler) HandleAck(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	req := &dto.PeerRequest{}
	if err := json.NewDecoder(r.Body).Decode(req); err != nil {
		http.Error(w, "Bad request: "+err.Error(), http.StatusBadRequest)
		return
	}

	if req.Name == "" {
		http.Error(w, "Name is required", http.StatusBadRequest)
		return
	}

	h.peer.Add(req.Name)
	w.WriteHeader(http.StatusCreated)
}

func (h *PeerHandler) HandleDone(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	req := &dto.PeerRequest{}
	if err := json.NewDecoder(r.Body).Decode(req); err != nil {
		http.Error(w, "Bad request: "+err.Error(), http.StatusBadRequest)
		return
	}

	if req.Name == "" {
		http.Error(w, "Name is required", http.StatusBadRequest)
		return
	}

	h.peer.Delete(req.Name)
	w.WriteHeader(http.StatusNoContent)
}
