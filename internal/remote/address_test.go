package remote

import (
	"net"
	"testing"
)

func TestInside(t *testing.T) {
	for _, c := range []struct {
		name, mac string
		want      bool
	}{
		{"vEthernet (WSL (Hyper-V firewall))", "00:15:5d:01:02:03", true},
		{"vEthernet (Default Switch)", "00:15:5d:01:02:03", true},
		{"VirtualBox Host-Only Network", "0a:00:27:00:00:05", true},
		{"VMware Network Adapter VMnet8", "00:50:56:c0:00:08", true},
		{"docker0", "02:42:01:02:03:04", true},
		{"br-0123456789ab", "02:42:01:02:03:04", true},
		{"virbr0", "52:54:00:01:02:03", true},
		{"bridge100", "", true},

		{"vEthernet (Home)", "a8:5e:45:01:02:03", false}, // shares the real card
		{"Ethernet", "00:15:5d:01:02:03", false},         // in a virtual machine: its only card
		{"eth0", "00:15:5d:01:02:03", false},
		{"ens160", "00:50:56:81:02:03", false},
		{"Wi-Fi", "a8:5e:45:01:02:03", false},
		{"en0", "a8:5e:45:01:02:03", false},
		{"br0", "a8:5e:45:01:02:03", false},
		{"bridge0", "a8:5e:45:01:02:03", false}, // a Mac's Thunderbolt ports
		{"tailscale0", "", false},
		{"Tailscale", "", false},
		{"utun4", "", false},
	} {
		var mac net.HardwareAddr
		if c.mac != "" {
			var err error
			if mac, err = net.ParseMAC(c.mac); err != nil {
				t.Fatal(err)
			}
		}
		if got := inside(c.name, mac); got != c.want {
			t.Errorf("inside(%q, %s) = %v, want %v", c.name, c.mac, got, c.want)
		}
	}
}
