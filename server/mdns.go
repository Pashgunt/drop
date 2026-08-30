package server

import (
	"io"
	"ldrop/utils"
	"log"
	"os"
	"strconv"
	"time"

	"github.com/hashicorp/mdns"
)

type MDNS struct {
	server *mdns.Server
}

func NewMDNS(listener *Listener, payload []string) (*MDNS, error) {
	hostname, _ := os.Hostname()
	instance := hostname + "-" + strconv.FormatInt(time.Now().UnixNano(), 10)
	zone, err := mdns.NewMDNSService(
		instance,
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
