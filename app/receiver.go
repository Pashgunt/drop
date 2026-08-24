package app

import (
	"context"
	"fmt"
	"ldrop/client"
	"ldrop/dto"
	"ldrop/service"
	"ldrop/utils"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"time"

	"github.com/hashicorp/mdns"
)

type Receiver struct {
	client        *client.HTTP
	peer          *utils.Peer
	mu            sync.Mutex
	ctx           context.Context
	ctxCancelFunc context.CancelFunc
	fileService   *service.FileService
}

func NewReceiver(ctx context.Context, client *client.HTTP) *Receiver {
	ctxReceiver, cancelReceiver := context.WithCancel(ctx)

	return &Receiver{
		client:        client,
		peer:          utils.NewPeer(),
		ctx:           ctxReceiver,
		ctxCancelFunc: cancelReceiver,
	}
}

func (r *Receiver) Listen() {
	rawCh := make(chan *mdns.ServiceEntry, 100)
	newTransferCh := make(chan *mdns.ServiceEntry, 10)

	go func() {
		for entry := range rawCh {
			key := entry.Name + entry.Host + strconv.Itoa(entry.Port)

			if result := r.peer.Add(key); !result {
				continue
			}

			select {
			case newTransferCh <- entry:
				fmt.Printf("Новая раздача: %s", key)
			case <-r.ctx.Done():
				return
			}
		}
	}()

	go func() {
		for entry := range newTransferCh {
			go func(entry *mdns.ServiceEntry) {
				const retryCount = 3

				if err := r.client.DoWithRetry(r.ctx, entry, r.client.Ack, retryCount); err != nil {
					return
				}

				shareFile := dto.NewShareFileDtoFromEntry(entry.Info)

				if shareFile.FileSize > 50*1<<20 {
					chRange := make(chan dto.FileRangeChunk, 100)
					r.client.DownloadRange(entry, shareFile, chRange)

					savePath := filepath.Join("./download", shareFile.FileName)
					outFile, err := os.OpenFile(savePath, os.O_CREATE|os.O_WRONLY, 0644)

					if err != nil {
						fmt.Errorf("failed to open file: %w", err)
					}

					defer outFile.Close()

					for chunk := range chRange {
						_, err = outFile.WriteAt(chunk.Content, int64(chunk.Start))
						if err != nil {
							fmt.Errorf("failed to write chunk at offset %d: %w", chunk.Start, err)
						}
					}
				} else {
					content, fileName, err := r.client.DownloadWithRetry(r.ctx, entry, shareFile, retryCount)

					if err == nil {
						r.fileService.Save(fileName, content)
					}
				}

				if err := r.client.DoWithRetry(r.ctx, entry, r.client.Done, retryCount); err != nil {
					return
				}
			}(entry)
		}
	}()

	ticker := time.NewTicker(5 * time.Second)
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

func (r *Receiver) Close() {
	r.ctxCancelFunc()
}
