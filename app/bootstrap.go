package app

import (
	"context"
	"ldrop/client"
	"ldrop/config"
	"ldrop/handler"
	"ldrop/service"
	"ldrop/utils"
)

type DI struct {
	Sender   *Sender
	Receiver *Receiver
}

func NewDI(ctx context.Context, cfg *config.Config) *DI {
	peerSender := utils.NewPeer()
	fileService := service.NewFileService(cfg.ExpandDownloadDir())
	peerHandler := handler.NewPeerHandler(peerSender)
	fileHandler := handler.NewFileHandler(fileService)

	return &DI{
		Sender:   NewSender(peerHandler, fileHandler, peerSender, fileService, cfg),
		Receiver: NewReceiver(ctx, client.NewHTTP(cfg.DeviceName), fileService),
	}
}
