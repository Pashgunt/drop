package app

import (
	"context"
	"ldrop/client"
	"ldrop/handler"
	"ldrop/server"
	"ldrop/utils"
)

type DI struct {
	Sender   *Sender
	Receiver *Receiver
}

func NewDI() *DI {
	peerSender := utils.NewPeer()
	peerHandler := handler.NewPeerHandler(peerSender)
	fileHandler := handler.NewFileHandler()

	return &DI{
		Sender:   NewSender(server.NewHTTP(peerHandler, fileHandler), peerSender),
		Receiver: NewReceiver(context.TODO(), client.NewHTTP()),
	}
}
