package mandiri

import (
	"net"
	"slices"
	"strings"
)

// Adapters of virtual machines, VPNs, and containers are not where office PCs
// reach the server, so they are listed after real network adapters.
var virtualNames = []string{"vethernet", "virtualbox", "vmware", "hyper-v", "docker", "br-", "veth", "virbr", "tailscale", "zerotier", "wsl", "loopback", "vpn", "tun", "tap"}

type candidate struct {
	ip      net.IP
	virtual bool
	route   bool
}

// LocalIPs lists the private IPv4 addresses of this PC, the one most likely
// used by office PCs first: the address of the default route on a real adapter.
func LocalIPs() []net.IP {
	var route net.IP
	if conn, err := net.Dial("udp4", "192.0.2.1:9"); err == nil {
		route = conn.LocalAddr().(*net.UDPAddr).IP
		conn.Close()
	}
	var list []candidate
	ifaces, _ := net.Interfaces()
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		name := strings.ToLower(iface.Name)
		virtual := slices.ContainsFunc(virtualNames, func(v string) bool { return strings.Contains(name, v) })
		addrs, _ := iface.Addrs()
		for _, addr := range addrs {
			n, ok := addr.(*net.IPNet)
			if !ok {
				continue
			}
			ip := n.IP.To4()
			if ip == nil || !ip.IsPrivate() || ip.IsLinkLocalUnicast() {
				continue
			}
			list = append(list, candidate{ip, virtual, ip.Equal(route)})
		}
	}
	slices.SortStableFunc(list, func(a, b candidate) int {
		score := func(c candidate) int {
			s := 0
			if c.virtual {
				s += 2
			}
			if !c.route {
				s++
			}
			return s
		}
		return score(a) - score(b)
	})
	ips := make([]net.IP, 0, len(list))
	for _, c := range list {
		ips = append(ips, c.ip)
	}
	return ips
}

// IsLocal reports whether addr (an http.Request RemoteAddr) is this PC.
func IsLocal(remote string) bool {
	host, _, err := net.SplitHostPort(remote)
	if err != nil {
		return false
	}
	ip := net.ParseIP(host)
	if ip == nil {
		return false
	}
	if ip.IsLoopback() {
		return true
	}
	addrs, _ := net.InterfaceAddrs()
	for _, a := range addrs {
		if n, ok := a.(*net.IPNet); ok && n.IP.Equal(ip) {
			return true
		}
	}
	return false
}
