package app

import (
	"context"
	"fmt"
	"io"
	"ldrop/client"
	"ldrop/dto"
	"ldrop/service"
	"ldrop/utils"
	"strconv"
	"time"

	"github.com/hashicorp/mdns"
)

type Receiver struct {
	client        *client.HTTP
	dedup         *utils.Set
	ctx           context.Context
	ctxCancelFunc context.CancelFunc
	fileService   *service.FileService
}

func NewReceiver(ctx context.Context, client *client.HTTP, fileService *service.FileService) *Receiver {
	ctxReceiver, cancelReceiver := context.WithCancel(ctx)

	return &Receiver{
		client:        client,
		dedup:         utils.NewSet(),
		ctx:           ctxReceiver,
		ctxCancelFunc: cancelReceiver,
		fileService:   fileService,
	}
}

func (r *Receiver) Listen() {
	rawCh := make(chan *mdns.ServiceEntry, 100)
	newTransferCh := make(chan *mdns.ServiceEntry, 10)

	go func() {
		for entry := range rawCh {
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

	shareFile, err := dto.NewShareFileDtoFromEntry(entry.Info)
	if err != nil {
		fmt.Println(err)
		return
	}

	if err := r.download(shareFile, entry); err != nil {
		fmt.Println(err)
		return
	}

	if err := r.client.DoWithRetry(r.ctx, entry, r.client.Done, utils.RetryCount); err != nil {
		fmt.Println(err)
		return
	}
}

func (r *Receiver) download(shareFile *dto.ShareFileDto, entry *mdns.ServiceEntry) error {
	if shareFile.FileSize > utils.RangeThreshold {
		out, err := r.fileService.OpenSaveFile(shareFile.FileName)
		if err != nil {
			return err
		}
		defer func() { _ = out.Close() }()

		return r.client.DownloadRange(r.ctx, entry, shareFile, out)
	}

	var body io.ReadCloser
	err := r.client.DoWithRetry(r.ctx, entry, func(e *mdns.ServiceEntry) error {
		b, err := r.client.Download(r.ctx, e, shareFile)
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

	return r.fileService.Save(shareFile.FileName, body)
}

func (r *Receiver) Close() {
	r.ctxCancelFunc()
}
