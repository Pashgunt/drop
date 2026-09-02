package server

import (
	"fmt"
	"io"
	"ldrop/utils"
	"log"
	"log/slog"
	"net"
	"strconv"
	"time"

	"github.com/hashicorp/mdns"
)

type MDNS struct {
	servers []*mdns.Server
}

func NewMDNS(listener *Listener, deviceName string, payload []string) (*MDNS, error) {
	entries := utils.LocalIfaceIPs()
	if len(entries) == 0 {
		return nil, fmt.Errorf("no usable LAN interface: connect to a network first")
	}

	byIface := map[string]*ifaceGroup{}
	var order []string
	for _, e := range entries {
		g, ok := byIface[e.Iface.Name]
		if !ok {
			ifi := e.Iface
			g = &ifaceGroup{iface: &ifi}
			byIface[e.Iface.Name] = g
			order = append(order, e.Iface.Name)
		}
		g.ips = append(g.ips, e.IP)
	}

	instanceSuffix := strconv.FormatInt(time.Now().UnixNano(), 10)
	discard := log.New(io.Discard, "", 0)

	m := &MDNS{}
	for _, name := range order {
		g := byIface[name]
		instance := deviceName + "-" + instanceSuffix

		zone, err := mdns.NewMDNSService(
			instance,
			utils.Service,
			"",
			"",
			listener.GetPort(),
			g.ips,
			payload,
		)
		if err != nil {
			_ = m.shutdownAll()
			return nil, fmt.Errorf("mdns zone on %s: %w", name, err)
		}

		srv, err := mdns.NewServer(&mdns.Config{
			Zone:   zone,
			Iface:  g.iface,
			Logger: discard,
		})
		if err != nil {
			_ = m.shutdownAll()
			return nil, fmt.Errorf("mdns server on %s: %w", name, err)
		}
		slog.Info("mdns advertising", "iface", name, "port", listener.GetPort(), "ips", g.ips)
		m.servers = append(m.servers, srv)
	}

	return m, nil
}

func (m *MDNS) Shutdown() error {
	return m.shutdownAll()
}

func (m *MDNS) shutdownAll() error {
	var firstErr error
	for _, s := range m.servers {
		if err := s.Shutdown(); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	m.servers = nil
	return firstErr
}

type ifaceGroup struct {
	iface *net.Interface
	ips   []net.IP
}
