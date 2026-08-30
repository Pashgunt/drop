package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"io"
	"ldrop/client"
	"ldrop/dto"
	"ldrop/service"
	"ldrop/utils"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/hashicorp/mdns"
)

type Receiver struct {
	client        *client.HTTP
	dedup         *utils.Set
	ctx           context.Context
	ctxCancelFunc context.CancelFunc
	fileService   *service.FileService
	offers        *OfferManager
	isSelf        func(sessionID string) bool
}

func NewReceiver(
	ctx context.Context,
	client *client.HTTP,
	fileService *service.FileService,
	offers *OfferManager,
	isSelf func(sessionID string) bool,
) *Receiver {
	ctxReceiver, cancelReceiver := context.WithCancel(ctx)

	if isSelf == nil {
		isSelf = func(string) bool { return false }
	}

	return &Receiver{
		client:        client,
		dedup:         utils.NewSet(),
		ctx:           ctxReceiver,
		ctxCancelFunc: cancelReceiver,
		fileService:   fileService,
		offers:        offers,
		isSelf:        isSelf,
	}
}

func (r *Receiver) Listen() {
	rawCh := make(chan *mdns.ServiceEntry, 100)
	newTransferCh := make(chan *mdns.ServiceEntry, 10)

	go func() {
		for entry := range rawCh {
			if !strings.Contains(entry.Name, utils.Service) {
				continue
			}
			summary, err := dto.NewSessionSummaryFromEntry(entry.Info)
			if err != nil {
				continue
			}
			if r.isSelf(summary.SessionID) {
				continue
			}

			key := entry.Name + entry.Host + strconv.Itoa(entry.Port)

			if !r.dedup.Add(key) {
				continue
			}

			select {
			case newTransferCh <- entry:
				slog.Info("новая раздача", "key", key)
			case <-r.ctx.Done():
				return
			}
		}
	}()

	go func() {
		for entry := range newTransferCh {
			go r.handleTransfer(entry)
		}
	}()

	ticker := time.NewTicker(utils.QueryInterval)
	defer ticker.Stop()

	mDNSClient := client.NewMDNS(rawCh)

	for {
		select {
		case <-r.ctx.Done():
			return
		case <-ticker.C:
			mDNSClient.Query(r.ctx)
		}
	}
}

func (r *Receiver) handleTransfer(entry *mdns.ServiceEntry) {
	if err := r.client.DoWithRetry(r.ctx, entry, r.client.Ack, utils.RetryCount); err != nil {
		slog.Error("ack failed", "err", err)
		return
	}

	summary, err := dto.NewSessionSummaryFromEntry(entry.Info)
	if err != nil {
		slog.Error("parse mDNS summary", "err", err)
		return
	}

	session, err := r.client.Manifest(r.ctx, entry, summary.SessionID)
	if err != nil {
		slog.Error("manifest", "err", err)
		return
	}

	offer := r.offers.Add(session, entry, senderName(entry))
	logOffer(offer)

	accepted, err := offer.Wait(r.ctx)
	r.offers.Remove(offer.ID)
	if err != nil {
		return
	}

	if !accepted {
		slog.Info("отклонено", "id", offer.ID)
		if err := r.client.DoWithRetry(r.ctx, entry, r.client.Done, utils.RetryCount); err != nil {
			slog.Error("done failed", "err", err)
		}
		return
	}

	transferCtx, transferCancel := context.WithCancel(r.ctx)
	r.offers.StartActive(offer.ID, session, transferCancel)
	defer func() {
		r.offers.EndActive(offer.ID)
		transferCancel()
	}()

	slog.Info("скачиваю", "id", offer.ID, "name", session.Name, "items", len(session.Items))

	for _, item := range session.Items {
		if err := r.downloadItem(transferCtx, entry, session.SessionID, offer.ID, item); err != nil {
			if errors.Is(err, context.Canceled) || errors.Is(transferCtx.Err(), context.Canceled) {
				slog.Info("отменено", "id", offer.ID)
			} else {
				slog.Error("ошибка", "id", offer.ID, "err", err)
			}
			if err := r.client.DoWithRetry(r.ctx, entry, r.client.Done, utils.RetryCount); err != nil {
				slog.Error("done failed", "err", err)
			}
			return
		}
	}

	if err := r.client.DoWithRetry(r.ctx, entry, r.client.Done, utils.RetryCount); err != nil {
		slog.Error("done failed", "err", err)
		return
	}
	slog.Info("готово", "id", offer.ID)
}

func (r *Receiver) downloadItem(ctx context.Context, entry *mdns.ServiceEntry, sessionID, offerID string, item *dto.ShareItem) error {
	switch item.Type {
	case dto.ItemFile:
		return r.downloadFile(ctx, entry, sessionID, offerID, item)
	case dto.ItemDir:
		return r.downloadDir(ctx, entry, sessionID, offerID, item)
	default:
		return fmt.Errorf("unknown item type: %s", item.Type)
	}
}

func (r *Receiver) downloadFile(ctx context.Context, entry *mdns.ServiceEntry, sessionID, offerID string, item *dto.ShareItem) error {
	prog := utils.NewProgress(fmt.Sprintf("[%s] %s", offerID, item.Name), item.Size)
	r.offers.SetProgress(offerID, prog)
	prog.Start()
	defer prog.Stop()

	var body io.ReadCloser
	err := r.client.DoWithRetry(ctx, entry, func(e *mdns.ServiceEntry) error {
		b, err := r.client.Download(ctx, e, sessionID, item.ItemID)
		if err != nil {
			return err
		}
		body = b
		return nil
	}, utils.RetryCount)
	if err != nil {
		return err
	}
	defer func() { _ = body.Close() }()

	var hasher hash.Hash
	src := prog.Reader(body)
	if item.Sha256 != "" {
		hasher = sha256.New()
		src = io.TeeReader(src, hasher)
	}

	if err := r.fileService.Save(item.Name, src); err != nil {
		return err
	}

	if hasher != nil {
		got := hex.EncodeToString(hasher.Sum(nil))
		if got != item.Sha256 {
			path := filepath.Join(r.fileService.DownloadDir(), item.Name)
			_ = os.Remove(path)
			return fmt.Errorf("sha256 mismatch: got %s, want %s", got, item.Sha256)
		}
		slog.Debug("checksum ok", "item", item.Name)
	}
	return nil
}

func (r *Receiver) downloadDir(ctx context.Context, entry *mdns.ServiceEntry, sessionID, offerID string, item *dto.ShareItem) error {
	prog := utils.NewProgress(fmt.Sprintf("[%s] %s", offerID, item.Name), -1)
	r.offers.SetProgress(offerID, prog)
	prog.Start()
	defer prog.Stop()

	body, err := r.client.DownloadArchive(ctx, entry, sessionID, item.ItemID)
	if err != nil {
		return err
	}
	defer func() { _ = body.Close() }()

	return r.fileService.ExtractDirArchive(item.Name, prog.Reader(body))
}

func senderName(entry *mdns.ServiceEntry) string {
	name := entry.Name
	if i := strings.Index(name, "."); i > 0 {
		name = name[:i]
	}
	if i := strings.LastIndex(name, "-"); i > 0 {
		name = name[:i]
	}
	if name == "" {
		return entry.Host
	}
	return name
}

func logOffer(o *Offer) {
	slog.Info("предложение",
		"id", o.ID, "from", o.From, "name", o.Session.Name,
		"items", len(o.Session.Items),
	)
	for _, it := range o.Session.Items {
		if it.Type == dto.ItemDir {
			slog.Debug("  offer item", "name", it.Name, "type", "dir")
		} else {
			slog.Debug("  offer item", "name", it.Name, "size", it.Size)
		}
	}
}

func (r *Receiver) Close() {
	r.ctxCancelFunc()
}
