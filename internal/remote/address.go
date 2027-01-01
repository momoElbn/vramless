package remote

import (
	"errors"
	"net"
	"net/netip"
	"regexp"
	"strings"
)

// Port is where a host listens. It is the same on every computer, so that a
// person types an address and nothing more.
const Port = "47821"

// errPublic is what a public address gets, on both sides.
var errPublic = errors.New("that address is on the internet: Vramless only connects over your home network or a private one, such as Tailscale")

var shared = netip.MustParsePrefix("100.64.0.0/10")

// Private reports whether an address is one of a home or private network.
// 100.64.0.0/10 is Tailscale's, and some internet providers' too: see
// ownAddresses.
func Private(a netip.Addr) bool {
	a = a.Unmap()
	return a.IsPrivate() || shared.Contains(a)
}

// mayCall is Private, or this very computer: a tunnel the person made.
func mayCall(a netip.Addr) bool { return Private(a) || a.Unmap().IsLoopback() }

// addrOf is the address of a connection's end.
func addrOf(a net.Addr) netip.Addr {
	if t, ok := a.(*net.TCPAddr); ok {
		return t.AddrPort().Addr()
	}
	return netip.Addr{}
}

// ownAddresses are this computer's private addresses. One that is public is
// left out, and there is no setting for that. So is one of a network that is
// only inside this computer: no other could call it.
func ownAddresses() []netip.Addr {
	var out []netip.Addr
	for _, n := range ownNetworks() {
		out = append(out, n.Addr())
	}
	return out
}

// ownNetworks are ownAddresses, each with the network it is on.
func ownNetworks() []netip.Prefix {
	cards, err := net.Interfaces()
	if err != nil {
		return nil
	}
	var out []netip.Prefix
	for _, c := range cards {
		if c.Flags&net.FlagUp == 0 || inside(c.Name, c.HardwareAddr) {
			continue
		}
		if nets, err := c.Addrs(); err == nil {
			out = append(out, privateOf(nets)...)
		}
	}
	return out
}

// insideNames are the networks that Docker, Podman, Kubernetes, libvirt, LXC,
// VMware and macOS's virtual machines make for what runs on this computer. A
// bridge that a person made, such as br0, may hold the home network's address.
var insideNames = regexp.MustCompile(`^(docker\d+|docker_gwbridge|br-[0-9a-f]{12}|veth.*|podman\d+|cni\d+|cni-podman\d+|flannel.*|virbr\d+|lxcbr\d+|lxdbr\d+|incusbr\d+|vmnet\d+|bridge1\d\d)$`)

// inside reports whether a network card is one that only this computer and its
// own virtual machines and containers are on.
func inside(name string, mac net.HardwareAddr) bool {
	switch m := mac.String(); {
	case strings.HasPrefix(m, "0a:00:27:"), // VirtualBox's host-only network
		strings.HasPrefix(m, "00:50:56:c0:"): // VMware's own, VMnet1 and VMnet8
		return true
	case strings.HasPrefix(name, "vEthernet ("):
		// Hyper-V's, such as WSL's. One that shares the real card has that card's
		// hardware address and the home network's IP address: it stays.
		return strings.HasPrefix(m, "00:15:5d:")
	}
	return insideNames.MatchString(name)
}

func privateOf(nets []net.Addr) []netip.Prefix {
	var out []netip.Prefix
	for _, n := range nets {
		ip, ok := n.(*net.IPNet)
		if !ok {
			continue
		}
		a, ok := netip.AddrFromSlice(ip.IP)
		if !ok || !Private(a) {
			continue
		}
		a = a.Unmap()
		// Tailscale gives a computer one address of its own. An internet provider
		// that uses the same range gives it a network, with strangers on it.
		ones, bits := ip.Mask.Size()
		if shared.Contains(a) && ones != bits {
			continue
		}
		out = append(out, netip.PrefixFrom(a, ones))
	}
	return out
}
