package remote

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"os"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestWaysOf(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		at   []string
		want string
	}{
		{nil, "[]"},
		{[]string{"100.101.102.103", "192.168.1.20", "fd7a:115c:a1e0::1"}, "[{192.168.1.20 false} {100.101.102.103 true}]"},
		{[]string{"10.0.0.5", "192.168.1.20", "fd00::5"}, "[{10.0.0.5 false} {192.168.1.20 false}]"},
		{[]string{"fd7a:115c:a1e0::1", "fd00::5"}, "[{fd00::5 false} {fd7a:115c:a1e0::1 true}]"}, // no shorter one
		{[]string{"192.168.1.20:5000"}, "[{192.168.1.20:5000 false}]"},
	} {
		if got := fmt.Sprint(WaysOf(c.at)); got != c.want {
			t.Errorf("WaysOf(%v) = %s, want %s", c.at, got, c.want)
		}
	}
}

func TestWhyNot(t *testing.T) {
	t.Parallel()
	home, tail := netip.MustParsePrefix("192.168.1.9/24"), netip.MustParsePrefix("100.101.102.9/32")
	dial := func(e error) error { return &net.OpError{Op: "dial", Err: os.NewSyscallError("connect", e)} }
	late := dial(context.DeadlineExceeded)
	for _, c := range []struct {
		system, at string
		own        []netip.Prefix
		err        error
		want       string
	}{
		{"linux", "studio", nil, &net.DNSError{Err: "no such host"}, "no computer goes by that name"},
		{"linux", "192.168.1.20", []netip.Prefix{home}, fmt.Errorf("%w: %w", errOther, errors.New("eof")), "Update Vramless on both"},
		{"linux", "192.168.1.20", []netip.Prefix{home}, dial(syscall.ECONNREFUSED), "Let my other computers"},
		{"windows", "192.168.1.20", []netip.Prefix{home}, dial(winRefused), "Let my other computers"},
		{"darwin", "100.101.102.103", []netip.Prefix{home}, late, "needs Tailscale, which isn't on here"},
		{"darwin", "fd7a:115c:a1e0::1", []netip.Prefix{home}, late, "needs Tailscale, which isn't on here"},
		{"darwin", "100.101.102.103", []netip.Prefix{home, tail}, late, "Tailscale doesn't reach"},
		{"linux", "10.0.0.20", []netip.Prefix{home, tail}, late, "another network"},
		{"darwin", " 192.168.1.20:47821 ", []netip.Prefix{home}, dial(syscall.EHOSTUNREACH), "Local Network"},
		{"linux", "192.168.1.20", []netip.Prefix{home}, dial(syscall.EHOSTUNREACH), "nothing answers"},
		{"darwin", "192.168.1.20", []netip.Prefix{home}, late, "firewall"},
		{"linux", "studio", []netip.Prefix{home}, late, "nothing answers"},
	} {
		if got := whyNot(c.system, c.own, c.at, c.err).Error(); !strings.Contains(got, c.want) {
			t.Errorf("%s, %s, %v: %q doesn't say %q", c.system, c.at, c.err, got, c.want)
		}
	}
}

// The system's own errors lead to the same words.
func TestPairingSaysWhyNot(t *testing.T) {
	t.Parallel()
	ln, err := new(net.ListenConfig).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	at := ln.Addr().String()
	go func() { // something else, which hangs up
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			_, _ = c.Write([]byte("HTTP/1.1 400 Bad Request\r\n\r\n"))
			_ = c.Close()
		}
	}()
	g := newTestGuest(t)
	if _, err := g.Pair(t.Context(), at, "ABCD-EFGH-JKMN-PQRS"); err == nil || !strings.Contains(err.Error(), "not as Vramless does") {
		t.Errorf("another program: %v", err)
	}
	_ = ln.Close()
	began := time.Now()
	if _, err := g.Pair(t.Context(), at, "ABCD-EFGH-JKMN-PQRS"); err == nil || !strings.Contains(err.Error(), "Let my other computers") {
		t.Errorf("nobody listens: %v, after %s", err, time.Since(began))
	}
}
