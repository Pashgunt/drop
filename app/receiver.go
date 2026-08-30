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
			go func(entry *mdns.ServiceEntry) {
				const retryCount = 3

				if err := r.client.DoWithRetry(r.ctx, entry, r.client.Ack, retryCount); err != nil {
					fmt.Println(err)
					return
				}

				shareFile, err := dto.NewShareFileDtoFromEntry(entry.Info)
				if err != nil {
					fmt.Println(err)
					return
				}

				if shareFile.FileSize > 50*1<<20 {
					chRange := make(chan dto.FileRangeChunk, 100)
					r.client.DownloadRange(entry, shareFile, chRange)

					savePath := filepath.Join("./download", filepath.Base(shareFile.FileName))
					if err := os.MkdirAll(filepath.Dir(savePath), 0o755); err != nil {
						fmt.Println(err)
						return
					}
					outFile, err := os.OpenFile(savePath, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o644)

					if err != nil {
						fmt.Println(err)
						return
					}

					for chunk := range chRange {
						if _, err := outFile.WriteAt(chunk.Content, chunk.Start); err != nil {
							fmt.Println(err)
						}
					}

					_ = outFile.Close()
				} else {
					content, fileName, err := r.client.DownloadWithRetry(r.ctx, entry, shareFile, retryCount)

					if err != nil {
						fmt.Println(err)

						return
					}

					if err := r.fileService.Save(fileName, content); err != nil {
						fmt.Println(err)
						return
					}
				}

				if err := r.client.DoWithRetry(r.ctx, entry, r.client.Done, retryCount); err != nil {
					fmt.Println(err)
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
