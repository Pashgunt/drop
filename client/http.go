package client

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strconv"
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

func (h *HTTP) buildURL(entry *mdns.ServiceEntry, path string) (string, error) {
	if entry == nil {
		return "", fmt.Errorf("service entry is nil")
	}

	addr := net.JoinHostPort(entry.AddrV4.String(), strconv.Itoa(entry.Port))

	return fmt.Sprintf("http://%s%s", addr, path), nil
}

func (h *HTTP) Ack(entry *mdns.ServiceEntry) error {
	url, err := h.buildURL(entry, "/ack")

	if err != nil {
		return fmt.Errorf("failed to build URL: %w", err)
	}

	postBody, err := json.Marshal(map[string]string{
		"name": h.hostname,
	})

	if err != nil {
		return fmt.Errorf("failed to marshal body: %w", err)
	}

	resp, err := h.client.Post(url, "application/json", bytes.NewBuffer(postBody))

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
	url, err := h.buildURL(entry, "/done")

	if err != nil {
		return fmt.Errorf("failed to build URL: %w", err)
	}

	postBody, err := json.Marshal(map[string]string{
		"name": h.hostname,
	})

	if err != nil {
		return fmt.Errorf("failed to marshal body: %w", err)
	}

	resp, err := h.client.Post(url, "application/json", bytes.NewBuffer(postBody))

	if err != nil {
		return fmt.Errorf("request failed: %w", err)
	}

	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("unexpected status code: %d", resp.StatusCode)
	}

	return nil
}

func (h *HTTP) Download(entry *mdns.ServiceEntry) ([]byte, error) {
	url, err := h.buildURL(entry, "/download")

	if err != nil {
		return nil, fmt.Errorf("failed to build URL: %w", err)
	}

	resp, err := h.client.Get(url + "?file=text.txt")

	if err != nil {
		return nil, fmt.Errorf("request failed: %w", err)
	}

	defer func() { _ = resp.Body.Close() }()

	body, err := io.ReadAll(resp.Body)

	if err != nil {
		return nil, fmt.Errorf("failed to read body: %w", err)
	}

	if resp.StatusCode != http.StatusOK {
		return body, fmt.Errorf("unexpected status code: %d", resp.StatusCode)
	}

	return body, nil
}
