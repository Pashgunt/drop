package server

import (
	"fmt"
	"net"
)

type Listener struct {
	listener net.Listener
}

// NewListener binds a TCP listener on the given port. Port 0 lets the
// OS pick a free port.
func NewListener(port int) (*Listener, error) {
	l, err := net.Listen("tcp", fmt.Sprintf(":%d", port))
	if err != nil {
		return nil, err
	}
	return &Listener{listener: l}, nil
}

func (l *Listener) GetPort() int {
	return l.listener.Addr().(*net.TCPAddr).Port
}

func (l *Listener) Shutdown() error {
	return l.listener.Close()
}

func (l *Listener) Listener() net.Listener {
	return l.listener
}
