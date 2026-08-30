package app

import (
	"context"
	"ldrop/client"
	"ldrop/handler"
	"ldrop/service"
	"ldrop/utils"
)

type DI struct {
	Sender   *Sender
	Receiver *Receiver
}

func NewDI(ctx context.Context) *DI {
	peerSender := utils.NewPeer()
	fileService := service.NewFileService()
	peerHandler := handler.NewPeerHandler(peerSender)
	fileHandler := handler.NewFileHandler(fileService)

	return &DI{
		Sender:   NewSender(peerHandler, fileHandler, peerSender, fileService),
		Receiver: NewReceiver(ctx, client.NewHTTP(), fileService),
	}
}
