package remote

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"runtime"
	"slices"
	"strings"
	"syscall"
)

// tailscale6 is what Tailscale gives every computer besides the one in shared.
var tailscale6 = netip.MustParsePrefix("fd7a:115c:a1e0::/48")

func ofTailscale(a netip.Addr) bool { return shared.Contains(a.Unmap()) || tailscale6.Contains(a) }

// Way is an address as a person is given it: one that works at home, or one that
// works anywhere, over Tailscale (D103).
type Way struct {
	Address  string `json:"address"`
	Anywhere bool   `json:"anywhere"`
}

// WaysOf are the addresses worth typing, those at home first. An IPv6 address is
// only one when there is no shorter way to the same place.
func WaysOf(addresses []string) []Way {
	var short, long []Way
	for _, s := range addresses {
		a, ok := addrIn(s)
		if !ok {
			continue
		}
		w := Way{Address: s, Anywhere: ofTailscale(a)}
		if a.Is4() {
			short = append(short, w)
		} else {
			long = append(long, w)
		}
	}
	out := slices.Clone(short)
	for _, w := range long {
		if !slices.ContainsFunc(short, func(s Way) bool { return s.Anywhere == w.Anywhere }) {
			out = append(out, w)
		}
	}
	slices.SortStableFunc(out, func(a, b Way) int {
		switch {
		case a.Anywhere == b.Anywhere:
			return 0
		case b.Anywhere:
			return -1
		}
		return 1
	})
	return out
}

// addrIn is the address in what was typed, with or without a port; not ok for a name.
func addrIn(s string) (netip.Addr, bool) {
	s = strings.TrimSpace(s)
	if host, _, err := net.SplitHostPort(s); err == nil {
		s = host
	}
	a, err := netip.ParseAddr(strings.Trim(s, "[]"))
	return a.Unmap(), err == nil
}

// errOther is what a connection ends with that was made, but not to a Vramless
// that this one understands.
var errOther = errors.New("not a Vramless that this one understands")

// The system's own numbers on Windows, where syscall's names mean others.
const (
	winUnreachable = syscall.Errno(10065) // WSAEHOSTUNREACH
	winRefused     = syscall.Errno(10061) // WSAECONNREFUSED
)

// whyNot says why no host answered at an address, and what the person can do
// about it. own are this computer's networks.
func whyNot(system string, own []netip.Prefix, address string, err error) error {
	var name *net.DNSError
	a, known := addrIn(address)
	on := func(fits func(netip.Addr) bool) bool {
		return slices.ContainsFunc(own, func(p netip.Prefix) bool { return fits(p.Addr()) })
	}
	switch {
	case errors.As(err, &name):
		return errors.New("no computer goes by that name here. Enter the address that the other one shows")
	case errors.Is(err, errOther):
		return errors.New("something answers at that address, but not as Vramless does. Update Vramless on both computers and try again")
	case errors.Is(err, context.Canceled):
		return errors.New("it was stopped")
	case known && ofTailscale(a) && !on(ofTailscale):
		return errors.New("that address needs Tailscale, which isn't on here. Turn it on and sign in with the account the other computer uses, or enter the address under “At home”")
	case errors.Is(err, syscall.ECONNREFUSED), errors.Is(err, winRefused):
		return errors.New("that computer is there, but Vramless doesn't let others in. Open Vramless there and turn on “Let my other computers use this one”")
	case known && ofTailscale(a):
		return errors.New("Tailscale doesn't reach that computer. Check that it is awake, and that Tailscale is on there with the same account as here") //nolint:staticcheck,revive // ST1005: a name
	case known && len(own) > 0 && !a.IsLoopback() && !slices.ContainsFunc(own, func(p netip.Prefix) bool { return p.Contains(a) }):
		return errors.New("that address is on another network than this computer. Put both on the same one, or use Tailscale on both and enter that address")
	case system == "darwin" && (errors.Is(err, syscall.EHOSTUNREACH) || errors.Is(err, winUnreachable)):
		// What macOS says when the person, or an update, left the app without the
		// permission. It says the same of a computer that is off.
		return errors.New("macOS may be keeping Vramless off your network. In System Settings, open Privacy & Security, then Local Network, and turn Vramless on. If it is on, check that the other computer is awake") //nolint:revive // a name
	}
	return errors.New("nothing answers at that address. Check that the other computer is awake and still shows it, and that its firewall allows Vramless")
}

func (g *Guest) whyNot(address string, err error) error {
	return whyNot(runtime.GOOS, ownNetworks(), address, err)
}
