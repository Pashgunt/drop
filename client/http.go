package client

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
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
	"sync"
	"time"

	"github.com/hashicorp/mdns"
	"github.com/quic-go/quic-go"
	"github.com/quic-go/quic-go/http3"
)

type HTTP struct {
	client       *http.Client
	hostname     string
	fingerprints sync.Map // "ip:port" → hex sha256
	qt           *quic.Transport
}

func NewHTTP(deviceName string) *HTTP {
	if deviceName == "" {
		deviceName, _ = os.Hostname()
	}

	h := &HTTP{hostname: deviceName}

	baseTLS := &tls.Config{
		InsecureSkipVerify: true,
		NextProtos:         []string{"h3"},
	}
	qcfg := &quic.Config{
		MaxStreamReceiveWindow:     utils.QUICStreamRecvWindow,
		MaxConnectionReceiveWindow: utils.QUICConnRecvWindow,
		KeepAlivePeriod:            utils.QUICKeepAlive,
	}

	transport := &http3.Transport{
		TLSClientConfig: baseTLS,
		QUICConfig:      qcfg,
	}

	// Custom Dial даёт нам per-connection TLS с VerifyPeerCertificate,
	// в котором мы знаем remote addr и можем сохранить fingerprint.
	if udpConn, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4zero, Port: 0}); err == nil {
		h.qt = &quic.Transport{Conn: udpConn}
		transport.Dial = func(ctx context.Context, addr string, tlsCfg *tls.Config, cfg *quic.Config) (*quic.Conn, error) {
			raddr, err := net.ResolveUDPAddr("udp", addr)
			if err != nil {
				return nil, err
			}
			cloned := tlsCfg.Clone()
			cloned.VerifyPeerCertificate = func(rawCerts [][]byte, _ [][]*x509.Certificate) error {
				if len(rawCerts) > 0 {
					sum := sha256.Sum256(rawCerts[0])
					h.fingerprints.Store(addr, hex.EncodeToString(sum[:]))
				}
				return nil
			}
			return h.qt.Dial(ctx, raddr, cloned, cfg)
		}
	}

	h.client = &http.Client{Transport: transport}
	return h
}

// Fingerprint возвращает hex sha256 сертификата удалённого сервера,
// перехваченный на TLS-handshake. Пустая строка — рукопожатия ещё не было.
func (h *HTTP) Fingerprint(entry *mdns.ServiceEntry) string {
	addr := net.JoinHostPort(entry.AddrV4.String(), strconv.Itoa(entry.Port))
	if v, ok := h.fingerprints.Load(addr); ok {
		return v.(string)
	}
	return ""
}

func (h *HTTP) buildURL(entry *mdns.ServiceEntry, path string, query map[string]string) (string, error) {
	if entry == nil {
		return "", fmt.Errorf("service entry is nil")
	}

	u := &url.URL{
		Scheme: "https",
		Host:   net.JoinHostPort(entry.AddrV4.String(), strconv.Itoa(entry.Port)),
		Path:   path,
	}

	if len(query) > 0 {
		q := u.Query()
		for k, v := range query {
			q.Set(k, v)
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

func (h *HTTP) Manifest(ctx context.Context, entry *mdns.ServiceEntry, sessionID string) (*dto.ShareSession, error) {
	preparedUrl, err := h.buildURL(entry, "/manifest", map[string]string{"session_id": sessionID})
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
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("unexpected status code: %d", resp.StatusCode)
	}

	session := &dto.ShareSession{}
	if err := json.NewDecoder(resp.Body).Decode(session); err != nil {
		return nil, fmt.Errorf("decode manifest: %w", err)
	}
	return session, nil
}

// Download streams the file body. Если startAt > 0 — отправляет
// Range: bytes=<startAt>- для возобновления. Caller must close.
func (h *HTTP) Download(ctx context.Context, entry *mdns.ServiceEntry, sessionID, itemID string, startAt int64) (io.ReadCloser, error) {
	preparedUrl, err := h.buildURL(entry, "/download", map[string]string{
		"session_id": sessionID,
		"item_id":    itemID,
	})
	if err != nil {
		return nil, fmt.Errorf("build URL: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, preparedUrl, nil)
	if err != nil {
		return nil, fmt.Errorf("new request: %w", err)
	}
	if startAt > 0 {
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-", startAt))
	}

	resp, err := h.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("request failed: %w", err)
	}

	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusPartialContent {
		_ = resp.Body.Close()
		return nil, fmt.Errorf("unexpected status code: %d", resp.StatusCode)
	}
	if startAt > 0 && resp.StatusCode != http.StatusPartialContent {
		_ = resp.Body.Close()
		return nil, fmt.Errorf("resume: server ignored Range")
	}

	return resp.Body, nil
}

func (h *HTTP) DownloadArchive(ctx context.Context, entry *mdns.ServiceEntry, sessionID, itemID string) (io.ReadCloser, error) {
	preparedUrl, err := h.buildURL(entry, "/archive", map[string]string{
		"session_id": sessionID,
		"item_id":    itemID,
	})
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
