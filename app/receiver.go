package app

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"ldrop/client"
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
					_ = r.client.Ack(entry)
					content, fileName, _ := r.client.Download(entry)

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
