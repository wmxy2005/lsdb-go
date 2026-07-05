package service

import (
	"net"
	"sort"
	"strconv"
	"strings"
)

type networkInterfaceAddresses struct {
	name  string
	flags net.Flags
	addrs []net.Addr
}

func localPhysicalIPv4Addrs() []string {
	physicalInterfaces, err := physicalInterfaces()
	if err != nil {
		physicalInterfaces = physicalInterfaceSet{}
	}

	ifaces, err := net.Interfaces()
	if err != nil {
		return nil
	}

	records := make([]networkInterfaceAddresses, 0, len(ifaces))
	for _, iface := range ifaces {
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		records = append(records, networkInterfaceAddresses{
			name:  iface.Name,
			flags: iface.Flags,
			addrs: addrs,
		})
	}
	return physicalIPv4Addrs(records, physicalInterfaces)
}

func physicalIPv4Addrs(ifaces []networkInterfaceAddresses, physicalInterfaces physicalInterfaceSet) []string {
	seen := map[string]bool{}
	ips := make([]string, 0)
	for _, iface := range ifaces {
		if !isPhysicalIPv4Interface(iface, physicalInterfaces) {
			continue
		}
		for _, addr := range iface.addrs {
			v4 := ipv4FromAddr(addr)
			if v4 == nil || !v4.IsPrivate() {
				continue
			}
			value := v4.String()
			if seen[value] {
				continue
			}
			seen[value] = true
			ips = append(ips, value)
		}
	}
	sort.Slice(ips, func(i, j int) bool {
		return ipv4AddrSortKey(ips[i]) < ipv4AddrSortKey(ips[j])
	})
	return ips
}

func isPhysicalIPv4Interface(iface networkInterfaceAddresses, physicalInterfaces physicalInterfaceSet) bool {
	name := normalizeNetworkInterfaceName(iface.name)
	if name == "" {
		return false
	}
	if iface.flags&net.FlagUp == 0 || iface.flags&net.FlagLoopback != 0 {
		return false
	}
	if isVirtualNetworkInterfaceName(name) {
		return false
	}
	if physicalInterfaces.verified && !physicalInterfaces.names[name] {
		return false
	}
	return true
}

func ipv4FromAddr(addr net.Addr) net.IP {
	if addr == nil {
		return nil
	}
	switch value := addr.(type) {
	case *net.IPNet:
		return value.IP.To4()
	case *net.IPAddr:
		return value.IP.To4()
	default:
		text := strings.TrimSpace(addr.String())
		if ip, _, err := net.ParseCIDR(text); err == nil {
			return ip.To4()
		}
		return net.ParseIP(text).To4()
	}
}

func ipv4AddrSortKey(ip string) uint32 {
	parts := strings.Split(ip, ".")
	if len(parts) != 4 {
		return 0
	}
	var key uint32
	for _, part := range parts {
		n, err := strconv.Atoi(part)
		if err != nil || n < 0 || n > 255 {
			return 0
		}
		key = key<<8 | uint32(n)
	}
	return key
}
