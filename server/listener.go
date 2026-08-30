package server

import (
	"crypto/tls"
	"fmt"
	"ldrop/utils"
	"net"
)

type Listener struct {
	conn *net.UDPConn
	tls  *tls.Config
}

// NewListener bindит UDP-сокет на порт. port=0 — свободный.
// tlsConf — обязателен (стабильная identity устройства). Если nil,
// генерируется одноразовый self-signed (для тестов и совместимости).
func NewListener(port int, tlsConf *tls.Config) (*Listener, error) {
	addr, err := net.ResolveUDPAddr("udp", fmt.Sprintf(":%d", port))
	if err != nil {
		return nil, err
	}
	conn, err := net.ListenUDP("udp", addr)
	if err != nil {
		return nil, err
	}
	_ = conn.SetReadBuffer(utils.UDPBufferSize)
	_ = conn.SetWriteBuffer(utils.UDPBufferSize)

	if tlsConf == nil {
		tlsConf, err = utils.GenerateSelfSignedTLS()
		if err != nil {
			_ = conn.Close()
			return nil, err
		}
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
