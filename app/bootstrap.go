package app

import (
	"context"
	"crypto/tls"
	"fmt"
	"ldrop/client"
	"ldrop/config"
	"ldrop/handler"
	"ldrop/service"
	"ldrop/utils"
	"log/slog"
	"os"
	"time"
)

type DI struct {
	Sender      *Sender
	Receiver    *Receiver
	Offers      *OfferManager
	KnownHosts  *utils.KnownHosts
	Peers       *PeerTracker
	History     *History
	Fingerprint string
}

func NewDI(ctx context.Context, cfg *config.Config) *DI {
	tlsConf, err := utils.LoadOrCreateTLS(cfg.CertPath(), cfg.KeyPath())
	if err != nil {
		fmt.Fprintln(os.Stderr, "tls:", err)
		os.Exit(1)
	}
	var ownFP string
	if len(tlsConf.Certificates) > 0 && len(tlsConf.Certificates[0].Certificate) > 0 {
		ownFP = utils.Fingerprint(tlsConf.Certificates[0].Certificate[0])
		slog.Debug("identity", "fingerprint", ownFP)
	}

	known := utils.LoadKnownHosts(cfg.KnownHostsPath())
	peers := NewPeerTracker(30*time.Second, cfg.DeviceName)
	history := NewHistory(200, cfg.HistoryPath())

	fileService := service.NewFileService(cfg.ExpandDownloadDir())
	fileHandler := handler.NewFileHandler(fileService)
	offers := NewOfferManager()

	sender := NewSender(fileHandler, fileService, cfg, tlsConf, history)
	fileHandler.SetProgressLookup(sender.GetSessionProgress)

	var ownCert *tls.Certificate
	if len(tlsConf.Certificates) > 0 {
		ownCert = &tlsConf.Certificates[0]
	}
	http := client.NewHTTP(cfg.DeviceName, ownCert)
	receiver := NewReceiver(ctx, http, fileService, offers, known, peers, history, cfg, sender.HasSession, ownFP)

	return &DI{
		Sender:      sender,
		Receiver:    receiver,
		Offers:      offers,
		KnownHosts:  known,
		Peers:       peers,
		History:     history,
		Fingerprint: ownFP,
	}
}
