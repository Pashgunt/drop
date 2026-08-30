package app

import (
	"context"
	"ldrop/client"
	"ldrop/config"
	"ldrop/handler"
	"ldrop/service"
)

type DI struct {
	Sender   *Sender
	Receiver *Receiver
	Offers   *OfferManager
}

func NewDI(ctx context.Context, cfg *config.Config) *DI {
	fileService := service.NewFileService(cfg.ExpandDownloadDir())
	fileHandler := handler.NewFileHandler(fileService)
	offers := NewOfferManager()

	sender := NewSender(fileHandler, fileService, cfg)
	fileHandler.SetProgressLookup(sender.GetSessionProgress)
	receiver := NewReceiver(ctx, client.NewHTTP(cfg.DeviceName), fileService, offers, sender.HasSession)

	return &DI{
		Sender:   sender,
		Receiver: receiver,
		Offers:   offers,
	}
}
