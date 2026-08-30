package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"ldrop/client"
	"ldrop/dto"
	"ldrop/service"
	"ldrop/utils"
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
			// hashicorp/mdns иногда прокидывает entries чужих сервисов
			// (например, _asquic._udp от iOS-устройств). Фильтруем.
			if !strings.Contains(entry.Name, utils.Service) {
				continue
			}

			// mDNS multicast возвращает нам и собственные анонсы —
			// игнорируем свои session_id, чтобы не показывать offer себе же.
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
				fmt.Printf("Новая раздача: %s\n", key)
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
		fmt.Println(err)
		return
	}

	summary, err := dto.NewSessionSummaryFromEntry(entry.Info)
	if err != nil {
		fmt.Println(err)
		return
	}

	session, err := r.client.Manifest(r.ctx, entry, summary.SessionID)
	if err != nil {
		fmt.Println(err)
		return
	}

	offer := r.offers.Add(session, entry, senderName(entry))
	printOffer(offer)

	accepted, err := offer.Wait(r.ctx)
	r.offers.Remove(offer.ID)
	if err != nil {
		return
	}

	if !accepted {
		fmt.Printf("[%s] отклонено\n", offer.ID)
		if err := r.client.DoWithRetry(r.ctx, entry, r.client.Done, utils.RetryCount); err != nil {
			fmt.Println(err)
		}
		return
	}

	transferCtx, transferCancel := context.WithCancel(r.ctx)
	r.offers.StartActive(offer.ID, session, transferCancel)
	defer func() {
		r.offers.EndActive(offer.ID)
		transferCancel()
	}()

	fmt.Printf("[%s] скачиваю %s (%d элементов)\n", offer.ID, session.Name, len(session.Items))

	for _, item := range session.Items {
		if err := r.downloadItem(transferCtx, entry, session.SessionID, offer.ID, item); err != nil {
			if errors.Is(err, context.Canceled) || errors.Is(transferCtx.Err(), context.Canceled) {
				fmt.Printf("[%s] отменено\n", offer.ID)
			} else {
				fmt.Printf("[%s] ошибка: %v\n", offer.ID, err)
			}
			if err := r.client.DoWithRetry(r.ctx, entry, r.client.Done, utils.RetryCount); err != nil {
				fmt.Println(err)
			}
			return
		}
	}

	if err := r.client.DoWithRetry(r.ctx, entry, r.client.Done, utils.RetryCount); err != nil {
		fmt.Println(err)
		return
	}
	fmt.Printf("[%s] готово\n", offer.ID)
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

	return r.fileService.Save(item.Name, prog.Reader(body))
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

func printOffer(o *Offer) {
	fmt.Printf("\nПредложение [%s] от %s: %s (элементов: %d)\n",
		o.ID, o.From, o.Session.Name, len(o.Session.Items))
	for _, it := range o.Session.Items {
		if it.Type == dto.ItemDir {
			fmt.Printf("  - %s (папка, lz4)\n", it.Name)
		} else {
			fmt.Printf("  - %s (%d байт)\n", it.Name, it.Size)
		}
	}
	fmt.Printf("подтвердить: accept %s   отклонить: reject %s\n", o.ID, o.ID)
}

func (r *Receiver) Close() {
	r.ctxCancelFunc()
}
