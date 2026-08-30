package server

import (
	"context"
	"errors"
	"fmt"
	"ldrop/handler"
	"ldrop/utils"
	"net/http"
	"time"
)

type HTTP struct {
	server      *http.Server
	peerHandler *handler.PeerHandler
	fileHandler *handler.FileHandler
}

func NewHTTP(
	peerHandler *handler.PeerHandler,
	fileHandler *handler.FileHandler,
) *HTTP {
	server := &HTTP{
		peerHandler: peerHandler,
		fileHandler: fileHandler,
	}

	mux := http.NewServeMux()
	server.registerRoutes(mux)

	server.server = &http.Server{
		Handler:      mux,
		ReadTimeout:  10 * time.Second,
		WriteTimeout: utils.SenderTimeout,
		IdleTimeout:  60 * time.Second,
	}

	return server
}

func (s *HTTP) registerRoutes(mux *http.ServeMux) {
	mux.HandleFunc("/ack", s.peerHandler.HandleAck)
	mux.HandleFunc("/done", s.peerHandler.HandleDone)
	mux.HandleFunc("/manifest", s.fileHandler.HandleManifest)
	mux.HandleFunc("/download", s.fileHandler.HandleDownload)
	mux.HandleFunc("/archive", s.fileHandler.HandleArchive)
}

func (s *HTTP) Start(listener *Listener) error {
	if err := s.server.Serve(listener.Listener()); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return fmt.Errorf("server error: %w", err)
	}

	return nil
}

func (s *HTTP) Close(ctx context.Context) error {
	return s.server.Shutdown(ctx)
}

// ForceClose немедленно закрывает все активные соединения без graceful.
// Используется при отмене раздачи, чтобы получатель сразу увидел EOF.
func (s *HTTP) ForceClose() error {
	return s.server.Close()
}
