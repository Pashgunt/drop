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

func LocalIPs() []net.IP {
	real, fallback := collectIPs(false), collectIPs(true)
	if len(real) > 0 {
		return real
	}
	return fallback
}

func collectIPs(includeVirtual bool) []net.IP {
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil
	}

	var v4, v6 []net.IP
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
			if ip4 := ip.To4(); ip4 != nil {
				v4 = append(v4, ip4)
			} else {
				v6 = append(v6, ip)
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
