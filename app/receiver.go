package app

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"ldrop/client"
	"ldrop/dto"
	"ldrop/utils"
	"os"
	"path/filepath"
	"strconv"
	"strings"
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
	entriesCh := make(chan *mdns.ServiceEntry, 4)
	defer close(entriesCh)

	go func() {
		for {
			select {
			case entry, ok := <-entriesCh:
				if !ok {
					continue
				}

				key := entry.Name + entry.Host + strconv.Itoa(entry.Port)

				if result := r.peer.Add(key); !result {
					continue
				}

				go func(entry *mdns.ServiceEntry) {
					//todo add try strategy
					_ = r.client.Ack(entry)

					shareFile := &dto.ShareFileDto{}

					infoStr := entry.Info
					var cleanInfo string

					if len(infoStr) > 0 && infoStr[0] == '"' {
						unquoted, err := strconv.Unquote(infoStr)
						if err == nil {
							cleanInfo = unquoted
						} else {
							cleanInfo = strings.ReplaceAll(infoStr, "\\", "")
						}
					} else {
						cleanInfo = strings.ReplaceAll(infoStr, "\\", "")
					}

					if err := json.Unmarshal([]byte(cleanInfo), shareFile); err != nil {
						fmt.Errorf("failed to parse entry info %q: %w", entry.Info, err)
					}

					if shareFile.FileSize > 50*1<<20 {
						chRange := make(chan dto.FileRangeChunk, 100)
						savePath := filepath.Join("./download", shareFile.FileName)
						outFile, err := os.OpenFile(savePath, os.O_CREATE|os.O_WRONLY, 0644)
						r.client.DownloadRange(entry, shareFile, chRange)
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
						content, fileName, _ := r.client.Download(entry, shareFile)

						savePath := filepath.Join("./download", fileName)
						outFile, err := os.Create(savePath)

						if err != nil {
							fmt.Errorf("failed to create file: %w", err)
						}

						_, err = io.Copy(outFile, bytes.NewReader(content))

						if err != nil {
							fmt.Errorf("failed to save file: %w", err)
						}

						outFile.Close()
					}

					_ = r.client.Done(entry)
				}(entry)
			case <-r.ctx.Done():
				return
			}
		}
	}()

	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()

	mDNSClient := client.NewMDNS(entriesCh)

	for {
		select {
		case <-r.ctx.Done():
			return
		case _, ok := <-ticker.C:
			if !ok {
				return
			}

			mDNSClient.Query(r.ctx)
		}
	}
}

func (r *Receiver) Close() {
	r.ctxCancelFunc()
}
