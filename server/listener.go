package server

import (
	"crypto/tls"
	"fmt"
	"ldrop/utils"
	"log/slog"
	"net"
)

type Listener struct {
	conn *net.UDPConn
	tls  *tls.Config
}

func NewListener(port int, tlsConf *tls.Config) (*Listener, error) {
	addr, err := net.ResolveUDPAddr("udp", fmt.Sprintf(":%d", port))
	if err != nil {
		return nil, err
	}
	conn, err := net.ListenUDP("udp", addr)
	if err != nil {
		return nil, err
	}
	if err := conn.SetReadBuffer(utils.UDPBufferSize); err != nil {
		slog.Warn("udp read buffer not raised — throughput may be limited (see README: rmem_max on Linux, sysctl on macOS)",
			"requested", utils.UDPBufferSize, "err", err)
	}
	if err := conn.SetWriteBuffer(utils.UDPBufferSize); err != nil {
		slog.Warn("udp write buffer not raised — throughput may be limited",
			"requested", utils.UDPBufferSize, "err", err)
	}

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
