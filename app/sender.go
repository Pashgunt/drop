package app

import (
	"context"
	"encoding/json"
	"ldrop/dto"
	"ldrop/server"
	"ldrop/utils"
	"time"
)

type Sender struct {
	httpServer *server.HTTP
	peer       *utils.Peer
}

func NewSender(httpServer *server.HTTP, peer *utils.Peer) *Sender {
	return &Sender{
		httpServer: httpServer,
		peer:       peer,
	}
}

func (s *Sender) Send(ctx context.Context, file *dto.ShareFileDto) {
	deadlineCtx, deadlineCancel := context.WithTimeout(ctx, 5*time.Minute)
	listener, err := server.NewListener()

	if err != nil {
		deadlineCancel()

		return
	}

	mDNSPPayload, _ := json.Marshal(file)
	mDNSServer, err := server.NewMDNS(listener, []string{string(mDNSPPayload)})

	if err != nil {
		_ = listener.Shutdown()
		deadlineCancel()

		return
	}

	go func() {
		if err = s.httpServer.Start(listener); err != nil {
			deadlineCancel()
		}
	}()

	go func() {
		<-deadlineCtx.Done()
		_ = mDNSServer.Shutdown()
		s.peer.WaitAll()
		shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer shutdownCancel()
		_ = s.httpServer.Close(shutdownCtx)
		_ = listener.Shutdown()
	}()
}
