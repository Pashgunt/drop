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
	Offers   *OfferManager
}

func NewDI(ctx context.Context, cfg *config.Config) *DI {
	peerSender := utils.NewPeer()
	fileService := service.NewFileService(cfg.ExpandDownloadDir())
	peerHandler := handler.NewPeerHandler(peerSender)
	fileHandler := handler.NewFileHandler(fileService)
	offers := NewOfferManager()

	sender := NewSender(peerHandler, fileHandler, peerSender, fileService, cfg)
	receiver := NewReceiver(ctx, client.NewHTTP(cfg.DeviceName), fileService, offers, sender.HasSession)

	return &DI{
		Sender:   sender,
		Receiver: receiver,
		Offers:   offers,
	}
}
