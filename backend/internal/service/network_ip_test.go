package service

import (
	"net"
	"reflect"
	"testing"
)

func TestPhysicalIPv4AddrsFiltersToPhysicalPrivateIPv4(t *testing.T) {
	ifaces := []networkInterfaceAddresses{
		{
			name:  "Wi-Fi",
			flags: net.FlagUp,
			addrs: []net.Addr{mustIPNet(t, "10.0.0.5/24"), mustIPNet(t, "2001:db8::1/64")},
		},
		{
			name:  "Ethernet",
			flags: net.FlagUp,
			addrs: []net.Addr{mustIPNet(t, "192.168.10.87/24")},
		},
		{
			name:  "vEthernet",
			flags: net.FlagUp,
			addrs: []net.Addr{mustIPNet(t, "172.16.0.2/16")},
		},
		{
			name:  "Loopback Pseudo-Interface 1",
			flags: net.FlagUp | net.FlagLoopback,
			addrs: []net.Addr{mustIPNet(t, "127.0.0.1/8")},
		},
		{
			name:  "Offline Ethernet",
			flags: 0,
			addrs: []net.Addr{mustIPNet(t, "192.168.20.7/24")},
		},
		{
			name:  "Public Ethernet",
			flags: net.FlagUp,
			addrs: []net.Addr{mustIPNet(t, "8.8.8.8/32")},
		},
	}
	physicalInterfaces := physicalInterfaceSet{
		names: map[string]bool{
			"ethernet":         true,
			"wi-fi":            true,
			"offline ethernet": true,
			"public ethernet":  true,
		},
		verified: true,
	}

	got := physicalIPv4Addrs(ifaces, physicalInterfaces)
	want := []string{"10.0.0.5", "192.168.10.87"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("physical IPv4 addrs = %#v, want %#v", got, want)
	}
}

func TestPhysicalIPv4AddrsFallsBackToNameFilteringWhenUnverified(t *testing.T) {
	ifaces := []networkInterfaceAddresses{
		{
			name:  "Ethernet",
			flags: net.FlagUp,
			addrs: []net.Addr{mustIPNet(t, "192.168.10.87/24")},
		},
		{
			name:  "Mihomo TUN",
			flags: net.FlagUp,
			addrs: []net.Addr{mustIPNet(t, "10.8.0.2/24")},
		},
		{
			name:  "Docker NAT",
			flags: net.FlagUp,
			addrs: []net.Addr{mustIPNet(t, "172.17.0.1/16")},
		},
	}

	got := physicalIPv4Addrs(ifaces, physicalInterfaceSet{})
	want := []string{"192.168.10.87"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("fallback physical IPv4 addrs = %#v, want %#v", got, want)
	}
}

func mustIPNet(t *testing.T, cidr string) *net.IPNet {
	t.Helper()
	ip, network, err := net.ParseCIDR(cidr)
	if err != nil {
		t.Fatal(err)
	}
	network.IP = ip
	return network
}
