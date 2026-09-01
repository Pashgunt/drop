package server

import (
	"fmt"
	"io"
	"ldrop/utils"
	"log"
	"log/slog"
	"strconv"
	"time"

	"github.com/hashicorp/mdns"
)

type MDNS struct {
	server *mdns.Server
}

func NewMDNS(listener *Listener, deviceName string, payload []string) (*MDNS, error) {
	instance := deviceName + "-" + strconv.FormatInt(time.Now().UnixNano(), 10)

	ips := utils.LocalIPs()
	if len(ips) == 0 {
		return nil, fmt.Errorf("no usable LAN interface: connect to a network first")
	}
	slog.Info("mdns advertising", "instance", instance, "port", listener.GetPort(), "ips", ips)

	zone, err := mdns.NewMDNSService(
		instance,
		utils.Service,
		"",
		"",
		listener.GetPort(),
		ips,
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
