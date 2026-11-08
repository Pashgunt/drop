package handler

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"ldrop/dto"
	"ldrop/utils"
	"log/slog"
	"net/http"
)

type PeerHandler struct {
	peer *utils.Peer
}

func NewPeerHandler(peer *utils.Peer) *PeerHandler {
	return &PeerHandler{peer: peer}
}

// peerCertFingerprint returns the SHA-256 hex of the first TLS peer
// certificate, or "" if no peer cert was presented. Server-side
// tls.Config sets RequireAnyClientCert so this should always be
// populated — an empty value indicates a misconfigured transport.
func peerCertFingerprint(r *http.Request) string {
	if r.TLS == nil || len(r.TLS.PeerCertificates) == 0 {
		return ""
	}
	sum := sha256.Sum256(r.TLS.PeerCertificates[0].Raw)
	return hex.EncodeToString(sum[:])
}

func (h *PeerHandler) HandleAck(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	req := &dto.PeerRequest{}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, utils.MaxJSONBody)).Decode(req); err != nil {
		http.Error(w, "Bad request: "+err.Error(), http.StatusBadRequest)
		return
	}

	if req.Name == "" {
		http.Error(w, "Name is required", http.StatusBadRequest)
		return
	}

	fp := peerCertFingerprint(r)
	if _, err := h.peer.Add(req.Name, fp); err != nil {
		if errors.Is(err, utils.ErrNameRebound) {
			slog.Warn("ack rejected: name rebound", "name", req.Name, "fp", fp)
			http.Error(w, "name already bound to a different fingerprint", http.StatusConflict)
			return
		}
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusCreated)
}

func (h *PeerHandler) HandleDone(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	req := &dto.PeerRequest{}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, utils.MaxJSONBody)).Decode(req); err != nil {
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
