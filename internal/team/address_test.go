package team

import (
	"errors"
	"net/netip"
	"slices"
	"testing"
	"time"

	"github.com/momoElbn/vramless/internal/awsx/awsfake"
)

// Both stores keep a member's address, and list the ones heard from lately.
func TestAddresses(t *testing.T) {
	now := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	memory := NewMemory()
	memory.SetNow(clock)
	dynamo := NewDynamo(awsfake.New("ca-central-1").Clients().DynamoDB, "vramless-dev-team")
	dynamo.SetNow(clock)
	start := now
	for name, s := range map[string]Store{"memory": memory, "dynamo": dynamo} {
		t.Run(name, func(t *testing.T) {
			now = start
			ctx := t.Context()
			home, office := netip.MustParseAddr("203.0.113.7"), netip.MustParseAddr("198.51.100.9")
			for _, m := range []Member{{UserID: "a", Context: Context1M, Address: home}, {UserID: "b", Context: Context1M}} {
				if _, err := s.Join(ctx, m, Capacity{}); err != nil {
					t.Fatal(err)
				}
			}
			list := func() []netip.Addr {
				t.Helper()
				members, err := s.ListMembers(ctx)
				if err != nil {
					t.Fatal(err)
				}
				got := Addresses(members, now)
				slices.SortFunc(got, netip.Addr.Compare)
				return got
			}
			if got := list(); !slices.Equal(got, []netip.Addr{home}) {
				t.Errorf("addresses = %v; b has none yet", got)
			}
			if err := s.SetAddress(ctx, "b", office); err != nil {
				t.Fatal(err)
			}
			if got := list(); !slices.Equal(got, []netip.Addr{office, home}) {
				t.Errorf("addresses = %v", got)
			}
			if err := s.SetAddress(ctx, "gone", office); !errors.Is(err, ErrNotFound) {
				t.Errorf("an unknown member's address: %v", err)
			}
			now = now.Add(AddressWindow + time.Minute)
			if err := s.Heartbeat(ctx, "b"); err != nil {
				t.Fatal(err)
			}
			if got := list(); !slices.Equal(got, []netip.Addr{office}) {
				t.Errorf("addresses a day later = %v, want b's only", got)
			}
		})
	}
}
