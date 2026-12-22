package main

import (
	"net"
	"net/netip"
	"os"
	"sort"
	"strings"
)

type address struct {
	Host  string `json:"host"`
	Label string `json:"label"`
}

var virtualAdapters = []string{"vethernet", "virtualbox", "vmware", "wsl", "docker", "hyper-v",
	"tailscale", "zerotier", "tap-", "tun", "wintun", "wireguard", "nordlynx", "vpn", "bluetooth", "br-", "veth"}

func isVirtual(name string) bool {
	name = strings.ToLower(name)
	for _, v := range virtualAdapters {
		if strings.Contains(name, v) {
			return true
		}
	}
	return false
}

// lanAddresses lists the addresses a phone could use, most likely first.
func lanAddresses() []address {
	// Dialling UDP sends nothing; it only asks the OS which route it would use.
	var primary string
	if c, err := net.Dial("udp4", "8.8.8.8:53"); err == nil {
		primary = c.LocalAddr().(*net.UDPAddr).IP.String()
		c.Close()
	}
	type candidate struct {
		address
		rank int
	}
	var found []candidate
	ifaces, _ := net.Interfaces()
	for _, i := range ifaces {
		if i.Flags&net.FlagUp == 0 || i.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, _ := i.Addrs()
		for _, a := range addrs {
			n, ok := a.(*net.IPNet)
			if !ok || n.IP.To4() == nil || n.IP.IsLinkLocalUnicast() {
				continue
			}
			ip := n.IP.String()
			rank := 1
			if isVirtual(i.Name) {
				rank = 3
			} else if ip == primary {
				rank = 0
			}
			found = append(found, candidate{address{ip, i.Name + " (" + ip + ")"}, rank})
		}
	}
	sort.SliceStable(found, func(a, b int) bool { return found[a].rank < found[b].rank })
	var out []address
	for _, f := range found {
		out = append(out, f.address)
	}
	if h := localName(); h != "" {
		out = append(out, address{h, "PC name (" + h + ")"})
	}
	return out
}

func localName() string {
	h, err := os.Hostname()
	if err != nil || h == "" {
		return ""
	}
	return strings.ToLower(strings.Split(h, ".")[0]) + ".local"
}

// onLocalNetwork refuses anything that did not come from this PC's own network,
// in case the port is ever exposed to the internet.
func onLocalNetwork(remote string) bool {
	ap, err := netip.ParseAddrPort(remote)
	if err != nil {
		return false
	}
	ip := ap.Addr().Unmap()
	if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() {
		return true
	}
	// Some campus and office networks hand out public addresses on Wi-Fi.
	addrs, _ := net.InterfaceAddrs()
	for _, a := range addrs {
		if n, ok := a.(*net.IPNet); ok && n.Contains(net.IP(ip.AsSlice())) {
			return true
		}
	}
	return false
}
