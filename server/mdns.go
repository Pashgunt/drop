package server

import (
	"io"
	"ldrop/utils"
	"log"
	"strconv"
	"time"

	"github.com/hashicorp/mdns"
)

type MDNS struct {
	server *mdns.Server
}

// NewMDNS registers a service instance. deviceName becomes the
// human-visible part of the mDNS instance name; a unix-nano suffix
// makes it unique per Send.
func NewMDNS(listener *Listener, deviceName string, payload []string) (*MDNS, error) {
	instance := deviceName + "-" + strconv.FormatInt(time.Now().UnixNano(), 10)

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

	srv, err := mdns.NewServer(&mdns.Config{
		Zone:   zone,
		Logger: log.New(io.Discard, "", 0),
	})
	if err != nil {
		return nil, err
	}

	return &MDNS{server: srv}, nil
}

func (m *MDNS) Shutdown() error {
	return m.server.Shutdown()
}
