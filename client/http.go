package client

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"ldrop/dto"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"sync"
	"time"

	"github.com/hashicorp/mdns"
)

type HTTP struct {
	client   *http.Client
	hostname string
}

func NewHTTP() *HTTP {
	hostname, _ := os.Hostname()

	return &HTTP{
		client:   &http.Client{Timeout: 10 * time.Second},
		hostname: hostname,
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
			q.Set("file_path", t.FilePath)
			q.Set("file_name", t.FileName)
		}

		u.RawQuery = q.Encode()
	}

	return u.String(), nil
}

func (h *HTTP) Ack(entry *mdns.ServiceEntry) error {
	preparedUrl, err := h.buildURL(entry, "/ack", nil)

	if err != nil {
		return fmt.Errorf("failed to build URL: %w", err)
	}

	postBody, err := json.Marshal(map[string]string{
		"name": h.hostname,
	})

	if err != nil {
		return fmt.Errorf("failed to marshal body: %w", err)
	}

	resp, err := h.client.Post(preparedUrl, "application/json", bytes.NewBuffer(postBody))

	if err != nil {
		return fmt.Errorf("request failed: %w", err)
	}

	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("unexpected status code: %d", resp.StatusCode)
	}

	return nil
}

func (h *HTTP) Done(entry *mdns.ServiceEntry) error {
	preparedUrl, err := h.buildURL(entry, "/done", nil)

	if err != nil {
		return fmt.Errorf("failed to build URL: %w", err)
	}

	postBody, err := json.Marshal(map[string]string{
		"name": h.hostname,
	})

	if err != nil {
		return fmt.Errorf("failed to marshal body: %w", err)
	}

	resp, err := h.client.Post(preparedUrl, "application/json", bytes.NewBuffer(postBody))

	if err != nil {
		return fmt.Errorf("request failed: %w", err)
	}

	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("unexpected status code: %d", resp.StatusCode)
	}

	return nil
}

func (h *HTTP) Download(entry *mdns.ServiceEntry, shareFile *dto.ShareFileDto) ([]byte, string, error) {
	preparedUrl, err := h.buildURL(entry, "/download", shareFile)

	if err != nil {
		return nil, "", fmt.Errorf("failed to build URL: %w", err)
	}

	resp, err := h.client.Get(preparedUrl)

	if err != nil {
		return nil, "", fmt.Errorf("request failed: %w", err)
	}

	defer func() { _ = resp.Body.Close() }()

	body, err := io.ReadAll(resp.Body)

	if err != nil {
		return nil, "", fmt.Errorf("failed to read body: %w", err)
	}

	if resp.StatusCode != http.StatusOK {
		return body, "", fmt.Errorf("unexpected status code: %d", resp.StatusCode)
	}

	return body, shareFile.FileName, nil
}

func (h *HTTP) DownloadRange(entry *mdns.ServiceEntry, shareFile *dto.ShareFileDto, chRange chan<- dto.FileRangeChunk) error {
	preparedUrl, err := h.buildURL(entry, "/download", shareFile)
	if err != nil {
		return fmt.Errorf("failed to build URL: %w", err)
	}

	const chunkSize = 5 * (1 << 20)
	numChunks := (shareFile.FileSize + chunkSize - 1) / chunkSize

	var wg sync.WaitGroup

	for i := 0; i < numChunks; i++ {
		start := i * chunkSize
		end := start + chunkSize - 1

		if end >= shareFile.FileSize {
			end = shareFile.FileSize - 1
		}

		wg.Add(1)
		go func(index, start, end int) {
			defer wg.Done()

			req, _ := http.NewRequest("GET", preparedUrl, nil)
			req.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", start, end))
			resp, _ := h.client.Do(req)
			defer resp.Body.Close()
			data, _ := io.ReadAll(resp.Body)

			chRange <- dto.FileRangeChunk{
				Start:   start,
				Content: data,
			}
		}(i, start, end)
	}

	go func() {
		wg.Wait()
		close(chRange)
	}()

	return nil
}
