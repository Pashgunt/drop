package server

import (
	"context"
	"errors"
	"fmt"
	"ldrop/handler"
	"ldrop/utils"
	"net/http"

	"github.com/quic-go/quic-go"
	"github.com/quic-go/quic-go/http3"
)

type HTTP struct {
	server      *http3.Server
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

	server.server = &http3.Server{
		Handler:    mux,
		QUICConfig: quicConfig(),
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
	s.server.TLSConfig = listener.TLSConfig()
	if err := s.server.Serve(listener.PacketConn()); err != nil && !errors.Is(err, http.ErrServerClosed) {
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

func quicConfig() *quic.Config {
	return &quic.Config{
		MaxStreamReceiveWindow:     utils.QUICStreamRecvWindow,
		MaxConnectionReceiveWindow: utils.QUICConnRecvWindow,
		KeepAlivePeriod:            utils.QUICKeepAlive,
	}
}
