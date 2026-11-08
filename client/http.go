package client

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"errors"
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

type expectation struct {
	fps    []string
	strict bool
}

type HTTP struct {
	client   *http.Client
	hostname string

	fpMu         sync.Mutex
	fingerprints map[string]string
	fpOrder      []string

	expectMu sync.RWMutex
	expect   map[string]expectation

	qt *quic.Transport
}

func NewHTTP(deviceName string, ownCert *tls.Certificate) *HTTP {
	if deviceName == "" {
		deviceName, _ = os.Hostname()
	}

	h := &HTTP{
		hostname:     deviceName,
		fingerprints: make(map[string]string),
		expect:       make(map[string]expectation),
	}

	baseTLS := &tls.Config{
		InsecureSkipVerify: true,
		NextProtos:         []string{"h3"},
	}
	if ownCert != nil {
		// Present our cert so the server can compute SAS and bind our
		// name↔fingerprint on /ack.
		baseTLS.Certificates = []tls.Certificate{*ownCert}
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

	if udpConn, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4zero, Port: 0}); err == nil {
		h.qt = &quic.Transport{Conn: udpConn}
		transport.Dial = func(ctx context.Context, addr string, tlsCfg *tls.Config, cfg *quic.Config) (*quic.Conn, error) {
			raddr, err := net.ResolveUDPAddr("udp", addr)
			if err != nil {
				return nil, err
			}
			cloned := tlsCfg.Clone()
			cloned.VerifyPeerCertificate = func(rawCerts [][]byte, _ [][]*x509.Certificate) error {
				if len(rawCerts) == 0 {
					return nil
				}
				sum := sha256.Sum256(rawCerts[0])
				fp := hex.EncodeToString(sum[:])
				h.storeFingerprint(addr, fp)
				if err := h.verifyExpected(addr, fp); err != nil {
					return err
				}
				return nil
			}
			return h.qt.Dial(ctx, raddr, cloned, cfg)
		}
	}

	h.client = &http.Client{Transport: transport}
	return h
}

func (h *HTTP) storeFingerprint(addr, fp string) {
	h.fpMu.Lock()
	defer h.fpMu.Unlock()
	if _, exists := h.fingerprints[addr]; exists {
		h.fingerprints[addr] = fp
		// Move to tail so a hot addr isn't aged out by its own refresh.
		for i, a := range h.fpOrder {
			if a == addr {
				h.fpOrder = append(h.fpOrder[:i], h.fpOrder[i+1:]...)
				break
			}
		}
		h.fpOrder = append(h.fpOrder, addr)
		return
	}
	if len(h.fpOrder) >= utils.FingerprintCacheCap {
		drop := h.fpOrder[0]
		h.fpOrder = h.fpOrder[1:]
		delete(h.fingerprints, drop)
	}
	h.fingerprints[addr] = fp
	h.fpOrder = append(h.fpOrder, addr)
}

func (h *HTTP) verifyExpected(addr, fp string) error {
	h.expectMu.RLock()
	e, ok := h.expect[addr]
	h.expectMu.RUnlock()
	if !ok || !e.strict {
		return nil
	}
	for _, want := range e.fps {
		if want == fp {
			return nil
		}
	}
	if len(e.fps) == 0 {
		return errors.New("tls: peer not in allow-list")
	}
	return errors.New("tls: peer fingerprint not in known_hosts (strict TOFU)")
}

// Expect records the fingerprints we trust for a given addr. When
// strict is true, a TLS handshake whose peer fingerprint is not in fps
// is aborted with an error.
func (h *HTTP) Expect(addr string, fps []string, strict bool) {
	h.expectMu.Lock()
	defer h.expectMu.Unlock()
	if len(fps) == 0 && !strict {
		delete(h.expect, addr)
		return
	}
	h.expect[addr] = expectation{fps: append([]string(nil), fps...), strict: strict}
}

// ClearExpect drops any recorded expectation for addr and evicts the
// cached fingerprint so a later session on the same host:port does not
// read a stale value.
func (h *HTTP) ClearExpect(addr string) {
	h.expectMu.Lock()
	delete(h.expect, addr)
	h.expectMu.Unlock()

	h.fpMu.Lock()
	if _, ok := h.fingerprints[addr]; ok {
		delete(h.fingerprints, addr)
		for i, a := range h.fpOrder {
			if a == addr {
				h.fpOrder = append(h.fpOrder[:i], h.fpOrder[i+1:]...)
				break
			}
		}
	}
	h.fpMu.Unlock()
}

// entryHost picks a usable IP from the mDNS entry, preferring IPv4 and
// falling back to IPv6 when the peer is advertised on a v6-only link.
func entryHost(entry *mdns.ServiceEntry) string {
	if entry.AddrV4 != nil && !entry.AddrV4.IsUnspecified() {
		return entry.AddrV4.String()
	}
	if entry.AddrV6 != nil && !entry.AddrV6.IsUnspecified() {
		return entry.AddrV6.String()
	}
	return ""
}

func (h *HTTP) Fingerprint(entry *mdns.ServiceEntry) string {
	addr := net.JoinHostPort(entryHost(entry), strconv.Itoa(entry.Port))
	h.fpMu.Lock()
	defer h.fpMu.Unlock()
	return h.fingerprints[addr]
}

// Addr returns the host:port form used for Expect/ClearExpect.
func (h *HTTP) Addr(entry *mdns.ServiceEntry) string {
	return net.JoinHostPort(entryHost(entry), strconv.Itoa(entry.Port))
}

func (h *HTTP) buildURL(entry *mdns.ServiceEntry, path string, query map[string]string) (string, error) {
	if entry == nil {
		return "", fmt.Errorf("service entry is nil")
	}
	host := entryHost(entry)
	if host == "" {
		return "", fmt.Errorf("service entry has no usable address")
	}

	u := &url.URL{
		Scheme: "https",
		Host:   net.JoinHostPort(host, strconv.Itoa(entry.Port)),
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

func (h *HTTP) Ack(ctx context.Context, entry *mdns.ServiceEntry) error {
	return h.postPeer(ctx, entry, "/ack", http.StatusCreated)
}

func (h *HTTP) Done(ctx context.Context, entry *mdns.ServiceEntry) error {
	return h.postPeer(ctx, entry, "/done", http.StatusNoContent)
}

func (h *HTTP) postPeer(ctx context.Context, entry *mdns.ServiceEntry, path string, expected int) error {
	preparedUrl, err := h.buildURL(entry, path, nil)
	if err != nil {
		return fmt.Errorf("build URL: %w", err)
	}

	postBody, err := json.Marshal(dto.PeerRequest{Name: h.hostname})
	if err != nil {
		return fmt.Errorf("marshal body: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, preparedUrl, bytes.NewBuffer(postBody))
	if err != nil {
		return fmt.Errorf("new request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := h.client.Do(req)
	if err != nil {
		return fmt.Errorf("request failed: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != expected {
		return fmt.Errorf("unexpected status code: %d", resp.StatusCode)
	}

	return nil
}

func (h *HTTP) DoWithRetry(ctx context.Context, entry *mdns.ServiceEntry, callback func(ctx context.Context, entry *mdns.ServiceEntry) error, retryCount int) error {
	var err error
	if err = callback(ctx, entry); err == nil {
		return nil
	}

	for try := 1; try <= retryCount; try++ {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Second * time.Duration(try)):
			if err = callback(ctx, entry); err == nil {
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

// Checksum fetches the sha256 for an item from the sender. Returns ""
// if the sender doesn't have it yet (hashing still in progress).
func (h *HTTP) Checksum(ctx context.Context, entry *mdns.ServiceEntry, sessionID, itemID string) (string, error) {
	preparedUrl, err := h.buildURL(entry, "/checksum", map[string]string{
		"session_id": sessionID,
		"item_id":    itemID,
	})
	if err != nil {
		return "", fmt.Errorf("build URL: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, preparedUrl, nil)
	if err != nil {
		return "", fmt.Errorf("new request: %w", err)
	}
	resp, err := h.client.Do(req)
	if err != nil {
		return "", fmt.Errorf("request failed: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode == http.StatusNotFound {
		return "", nil
	}
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("unexpected status code: %d", resp.StatusCode)
	}
	var body struct {
		Sha256 string `json:"sha256"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		return "", fmt.Errorf("decode checksum: %w", err)
	}
	return body.Sha256, nil
}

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
