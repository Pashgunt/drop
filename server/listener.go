package server

import "net"

type Listener struct {
	listener net.Listener
}

func NewListener() (*Listener, error) {
	listener, err := net.Listen("tcp", ":0")

	if err != nil {
		return nil, err
	}

	return &Listener{listener: listener}, nil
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
