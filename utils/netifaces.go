package utils

import (
	"net"
	"strings"
)

var virtualIfacePrefixes = []string{
	"docker", "br-", "veth", "virbr",
	"vboxnet", "vmnet", "vnet", "vethernet",
	"tun", "tap", "utun",
	"awdl", "llw",
	"wg", "zt", "tailscale", "ts",
}

type IfaceIP struct {
	Iface net.Interface
	IP    net.IP
}

func LocalIfaceIPs() []IfaceIP {
	physical := collectIfaceIPs(false)
	if len(physical) > 0 {
		return physical
	}
	return collectIfaceIPs(true)
}

func LocalIPs() []net.IP {
	entries := LocalIfaceIPs()
	out := make([]net.IP, 0, len(entries))
	for _, e := range entries {
		out = append(out, e.IP)
	}
	return out
}

func collectIfaceIPs(includeVirtual bool) []IfaceIP {
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil
	}

	var v4, v6 []IfaceIP
	for _, ifi := range ifaces {
		if ifi.Flags&net.FlagUp == 0 || ifi.Flags&net.FlagLoopback != 0 {
			continue
		}
		if !includeVirtual && isVirtualIface(ifi.Name) {
			continue
		}
		addrs, err := ifi.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			var ip net.IP
			switch v := a.(type) {
			case *net.IPNet:
				ip = v.IP
			case *net.IPAddr:
				ip = v.IP
			}
			if ip == nil || ip.IsLoopback() || ip.IsUnspecified() || ip.IsLinkLocalUnicast() || ip.IsMulticast() {
				continue
			}
			entry := IfaceIP{Iface: ifi, IP: ip}
			if ip4 := ip.To4(); ip4 != nil {
				entry.IP = ip4
				v4 = append(v4, entry)
			} else {
				v6 = append(v6, entry)
			}
		}
	}
	return append(v4, v6...)
}

func isVirtualIface(name string) bool {
	lower := strings.ToLower(name)
	for _, p := range virtualIfacePrefixes {
		if strings.HasPrefix(lower, p) {
			return true
		}
	}
	return false
}
