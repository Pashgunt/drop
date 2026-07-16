package server

import (
	"io"
	"ldrop/utils"
	"log"
	"os"

	"github.com/hashicorp/mdns"
)

type MDNS struct {
	server *mdns.Server
}

func NewMDNS(listener *Listener, payload []string) (*MDNS, error) {
	hostname, _ := os.Hostname()
	zone, err := mdns.NewMDNSService(
		hostname,
		utils.Service,
		"",
		"",
		listener.GetPort(),
		nil,
		payload,
	)

	if err != nil {
		return nil, err
	}

	server, err := mdns.NewServer(&mdns.Config{
		Zone:   zone,
		Logger: log.New(io.Discard, "", 0),
	})

	if err != nil {
		return nil, err
	}

	return &MDNS{server: server}, nil
}

func (m *MDNS) Shutdown() error {
	return m.server.Shutdown()
}
