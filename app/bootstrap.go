package app

import (
	"context"
	"fmt"
	"ldrop/client"
	"ldrop/config"
	"ldrop/handler"
	"ldrop/service"
	"ldrop/utils"
	"log/slog"
	"os"
)

type DI struct {
	Sender      *Sender
	Receiver    *Receiver
	Offers      *OfferManager
	KnownHosts  *utils.KnownHosts
	Fingerprint string
}

func NewDI(ctx context.Context, cfg *config.Config) *DI {
	tlsConf, err := utils.LoadOrCreateTLS(cfg.CertPath(), cfg.KeyPath())
	if err != nil {
		fmt.Fprintln(os.Stderr, "tls:", err)
		os.Exit(1)
	}
	// fingerprint нашего собственного cert — TUI показывает как "своё лицо".
	var ownFP string
	if len(tlsConf.Certificates) > 0 && len(tlsConf.Certificates[0].Certificate) > 0 {
		ownFP = utils.Fingerprint(tlsConf.Certificates[0].Certificate[0])
		slog.Debug("identity", "fingerprint", ownFP)
	}

	known := utils.LoadKnownHosts(cfg.KnownHostsPath())

	fileService := service.NewFileService(cfg.ExpandDownloadDir())
	fileHandler := handler.NewFileHandler(fileService)
	offers := NewOfferManager()

	sender := NewSender(fileHandler, fileService, cfg, tlsConf)
	fileHandler.SetProgressLookup(sender.GetSessionProgress)

	http := client.NewHTTP(cfg.DeviceName)
	receiver := NewReceiver(ctx, http, fileService, offers, known, sender.HasSession)

	return &DI{
		Sender:      sender,
		Receiver:    receiver,
		Offers:      offers,
		KnownHosts:  known,
		Fingerprint: ownFP,
	}
}
