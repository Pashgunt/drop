package client

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"ldrop/dto"
	"ldrop/utils"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"time"

	"github.com/hashicorp/mdns"
	"golang.org/x/sync/errgroup"
)

type HTTP struct {
	client   *http.Client
	hostname string
}

func NewHTTP(deviceName string) *HTTP {
	if deviceName == "" {
		deviceName, _ = os.Hostname()
	}

	transport := &http.Transport{
		ResponseHeaderTimeout: utils.HTTPHeaderTimeout,
	}

	return &HTTP{
		client:   &http.Client{Transport: transport},
		hostname: deviceName,
	}
}

func (h *HTTP) buildURL(entry *mdns.ServiceEntry, path string, query any) (string, error) {
	if entry == nil {
		return "", fmt.Errorf("service entry is nil")
	}

	u := &url.URL{
		Scheme: "http",
		Host:   net.JoinHostPort(entry.AddrV4.String(), strconv.Itoa(entry.Port)),
		Path:   path,
	}

	if query != nil {
		q := u.Query()

		switch t := query.(type) {
		case *dto.ShareFileDto:
			q.Set("file_id", t.FileID)
		}

		u.RawQuery = q.Encode()
	}

	return u.String(), nil
}

func (h *HTTP) Ack(entry *mdns.ServiceEntry) error {
	return h.postPeer(entry, "/ack", http.StatusCreated)
}

func (h *HTTP) Done(entry *mdns.ServiceEntry) error {
	return h.postPeer(entry, "/done", http.StatusNoContent)
}

func (h *HTTP) postPeer(entry *mdns.ServiceEntry, path string, expected int) error {
	preparedUrl, err := h.buildURL(entry, path, nil)
	if err != nil {
		return fmt.Errorf("build URL: %w", err)
	}

	postBody, err := json.Marshal(dto.PeerRequest{Name: h.hostname})
	if err != nil {
		return fmt.Errorf("marshal body: %w", err)
	}

	resp, err := h.client.Post(preparedUrl, "application/json", bytes.NewBuffer(postBody))
	if err != nil {
		return fmt.Errorf("request failed: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != expected {
		return fmt.Errorf("unexpected status code: %d", resp.StatusCode)
	}

	return nil
}

func (h *HTTP) DoWithRetry(ctx context.Context, entry *mdns.ServiceEntry, callback func(entry *mdns.ServiceEntry) error, retryCount int) error {
	var err error
	if err = callback(entry); err == nil {
		return nil
	}

	for try := 1; try <= retryCount; try++ {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Second * time.Duration(try)):
			if err = callback(entry); err == nil {
				return nil
			}
		}
	}

	return err
}

// Download ststreams the file body. Caller must close the reader.
func (h *HTTP) Download(ctx context.Context, entry *mdns.ServiceEntry, shareFile *dto.ShareFileDto) (io.ReadCloser, error) {
	preparedUrl, err := h.buildURL(entry, "/download", shareFile)
	if err != nil {
		return nil, fmt.Errorf("build URL: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, preparedUrl, nil)
	if err != nil {
		return nil, fmt.Errorf("new request: %w", err)
	}

	resp, err := h.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("request failed: %w", err)
	}

	if resp.StatusCode != http.StatusOK {
		_ = resp.Body.Close()
		return nil, fmt.Errorf("unexpected status code: %d", resp.StatusCode)
	}

	return resp.Body, nil
}

// DownloadRange fetches the file in parallel range requests, writing
// each chunk at the correct offset directly into out. It bounds
// concurrency to utils.MaxRangeParallel so memory stays flat.
func (h *HTTP) DownloadRange(ctx context.Context, entry *mdns.ServiceEntry, shareFile *dto.ShareFileDto, out *os.File) error {
	preparedUrl, err := h.buildURL(entry, "/download", shareFile)
	if err != nil {
		return fmt.Errorf("build URL: %w", err)
	}

	const chunkSize int64 = utils.ChunkSize
	numChunks := (shareFile.FileSize + chunkSize - 1) / chunkSize

	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(utils.MaxRangeParallel)

	for i := int64(0); i < numChunks; i++ {
		start := i * chunkSize
		end := start + chunkSize - 1
		if end >= shareFile.FileSize {
			end = shareFile.FileSize - 1
		}

		g.Go(func() error {
			req, err := http.NewRequestWithContext(gctx, http.MethodGet, preparedUrl, nil)
			if err != nil {
				return fmt.Errorf("new request: %w", err)
			}
			req.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", start, end))

			resp, err := h.client.Do(req)
			if err != nil {
				return fmt.Errorf("request failed: %w", err)
			}
			defer func() { _ = resp.Body.Close() }()

			if resp.StatusCode != http.StatusPartialContent && resp.StatusCode != http.StatusOK {
				return fmt.Errorf("unexpected status code: %d", resp.StatusCode)
			}

			writer := &offsetWriter{file: out, off: start}
			if _, err := io.Copy(writer, resp.Body); err != nil {
				return fmt.Errorf("copy chunk: %w", err)
			}
			return nil
		})
	}

	return g.Wait()
}

// offsetWriter writes sequentially into a file at an increasing offset
// using pwrite so parallel range downloads don't fight over the file
// cursor.
type offsetWriter struct {
	file *os.File
	off  int64
}

func (w *offsetWriter) Write(p []byte) (int, error) {
	n, err := w.file.WriteAt(p, w.off)
	w.off += int64(n)
	return n, err
}
