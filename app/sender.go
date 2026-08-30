package app

import (
	"context"
	"encoding/json"
	"fmt"
	"ldrop/config"
	"ldrop/dto"
	"ldrop/handler"
	"ldrop/server"
	"ldrop/service"
	"ldrop/utils"
	"time"
)

type Sender struct {
	peerHandler *handler.PeerHandler
	fileHandler *handler.FileHandler
	peer        *utils.Peer
	fileService *service.FileService
	cfg         *config.Config
}

func NewSender(
	peerHandler *handler.PeerHandler,
	fileHandler *handler.FileHandler,
	peer *utils.Peer,
	fileService *service.FileService,
	cfg *config.Config,
) *Sender {
	return &Sender{
		peerHandler: peerHandler,
		fileHandler: fileHandler,
		peer:        peer,
		fileService: fileService,
		cfg:         cfg,
	}
}

func (s *Sender) Send(ctx context.Context, file *dto.ShareFileDto) error {
	deadlineCtx, deadlineCancel := context.WithTimeout(ctx, utils.SenderTimeout)

	listener, err := server.NewListener(s.cfg.Port)
	if err != nil {
		deadlineCancel()
		return fmt.Errorf("listen: %w", err)
	}

	mDNSPayload, err := json.Marshal(file)
	if err != nil {
		_ = listener.Shutdown()
		deadlineCancel()
		return fmt.Errorf("marshal payload: %w", err)
	}

	mDNSServer, err := server.NewMDNS(listener, s.cfg.DeviceName, []string{string(mDNSPayload)})
	if err != nil {
		_ = listener.Shutdown()
		deadlineCancel()
		return fmt.Errorf("mdns: %w", err)
	}

	httpServer := server.NewHTTP(s.peerHandler, s.fileHandler)

	go func() {
		if err := httpServer.Start(listener); err != nil {
			fmt.Println(err)
			deadlineCancel()
		}
	}()

	s.fileService.Share(file)

	// Готово, когда после первого пира счётчик активных вернулся в 0.
	allDoneCh := make(chan struct{})
	go func() {
		select {
		case <-s.peer.Started():
		case <-deadlineCtx.Done():
			return
		}
		s.peer.WaitAll()
		close(allDoneCh)
	}()

	go func() {
		select {
		case <-deadlineCtx.Done():
		case <-allDoneCh:
		}
		_ = mDNSServer.Shutdown()
		s.peer.WaitAll()
		s.fileService.Remove(file.FileID)
		shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer shutdownCancel()
		_ = httpServer.Close(shutdownCtx)
		_ = listener.Shutdown()
		deadlineCancel()
	}()

	return nil
}
