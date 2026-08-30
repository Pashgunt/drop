package server

import (
	"crypto/tls"
	"fmt"
	"ldrop/utils"
	"net"
)

// Listener держит UDP-сокет и TLS-конфиг для QUIC/HTTP3.
type Listener struct {
	conn *net.UDPConn
	tls  *tls.Config
}

// NewListener bindит UDP-сокет на порт. port=0 — свободный.
// TLS-конфиг генерируется каждый раз новый (self-signed, срок 24 ч).
func NewListener(port int) (*Listener, error) {
	addr, err := net.ResolveUDPAddr("udp", fmt.Sprintf(":%d", port))
	if err != nil {
		return nil, err
	}
	conn, err := net.ListenUDP("udp", addr)
	if err != nil {
		return nil, err
	}
	// Best-effort: OS может ограничить сверху (см. sysctl net.inet.udp.recvspace).
	_ = conn.SetReadBuffer(utils.UDPBufferSize)
	_ = conn.SetWriteBuffer(utils.UDPBufferSize)

	tlsConf, err := utils.GenerateSelfSignedTLS()
	if err != nil {
		_ = conn.Close()
		return nil, err
	}
	return &Listener{conn: conn, tls: tlsConf}, nil
}

func (l *Listener) GetPort() int {
	return l.conn.LocalAddr().(*net.UDPAddr).Port
}

func (l *Listener) Shutdown() error {
	return l.conn.Close()
}

func (l *Listener) PacketConn() net.PacketConn {
	return l.conn
}

func (l *Listener) TLSConfig() *tls.Config {
	return l.tls
}
