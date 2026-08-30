package app

import (
	"context"
	"encoding/json"
	"fmt"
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
}

func NewSender(
	peerHandler *handler.PeerHandler,
	fileHandler *handler.FileHandler,
	peer *utils.Peer,
	fileService *service.FileService,
) *Sender {
	return &Sender{
		peerHandler: peerHandler,
		fileHandler: fileHandler,
		peer:        peer,
		fileService: fileService,
	}
}

func (s *Sender) Send(ctx context.Context, file *dto.ShareFileDto) error {
	deadlineCtx, deadlineCancel := context.WithTimeout(ctx, 5*time.Minute)

	listener, err := server.NewListener()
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

	mDNSServer, err := server.NewMDNS(listener, []string{string(mDNSPayload)})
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

	go func() {
		<-deadlineCtx.Done()
		_ = mDNSServer.Shutdown()
		s.peer.WaitAll()
		s.fileService.Remove(file.FileName)
		shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer shutdownCancel()
		_ = httpServer.Close(shutdownCtx)
		_ = listener.Shutdown()
	}()

	return nil
}
