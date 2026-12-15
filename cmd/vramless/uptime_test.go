package main

import (
	"log/slog"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	ec2types "github.com/aws/aws-sdk-go-v2/service/ec2/types"

	"github.com/momoElbn/vramless/internal/awsx"
	"github.com/momoElbn/vramless/internal/awsx/awsfake"
	"github.com/momoElbn/vramless/internal/meter"
	"github.com/momoElbn/vramless/internal/wake/asg"
)

// An uptime row gets the Spot price of its instance's type and zone at its
// launch, and `vramless cost` prices the GPU time with it. The prices are
// made up.
func TestUptimeRowsCarryTheSpotPrice(t *testing.T) {
	store, err := meter.OpenSQLite(filepath.Join(t.TempDir(), "usage.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	cloud := awsfake.New(testRegion)
	t0 := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)
	price := func(az, usd string, at time.Time) ec2types.SpotPrice {
		return ec2types.SpotPrice{InstanceType: "g7e.2xlarge", AvailabilityZone: aws.String(az), SpotPrice: aws.String(usd), Timestamp: aws.Time(at)}
	}
	cloud.SpotHistory = []ec2types.SpotPrice{
		price("ca-central-1a", "2.00", t0.Add(-time.Hour)),
		price("ca-central-1a", "3.00", t0.Add(30*time.Minute)), // after the launch: not its price
		price("ca-central-1b", "9.00", t0.Add(-time.Hour)),     // another zone
	}
	now := t0.Add(time.Hour)
	rec := &uptimeRecorder{store: store, stack: "dev", clients: cloud.Clients(), logger: slog.New(slog.DiscardHandler),
		now: func() time.Time { return now }}
	running := []asg.Instance{{Instance: awsx.Instance{ID: "i-1", Type: "g7e.2xlarge", AZ: "ca-central-1a"}, Launch: t0}}

	rec.record(t.Context(), running)
	rec.record(t.Context(), running)
	now = t0.Add(2 * time.Hour)
	rec.record(t.Context(), nil) // it's gone: the row ends now

	rows, err := store.Uptimes(t.Context(), meter.Filter{Stack: "dev"})
	if err != nil || len(rows) != 1 || rows[0].SpotPrice != 2.00 || !rows[0].End.Equal(now) {
		t.Fatalf("rows = %+v, %v", rows, err)
	}
	lookups := 0
	for _, c := range cloud.Calls() {
		if strings.HasPrefix(c, "DescribeSpotPriceHistory") {
			lookups++
		}
	}
	if lookups != 1 {
		t.Errorf("%d Spot price lookups for one instance", lookups)
	}
	rep := meter.Summarize("dev", t0, now, meter.ByNone, meter.Prices{}, nil, rows)
	if rep.GPU.Hours != 2 || rep.GPU.CostUSD != 4 || rep.GPU.UnpricedHours != 0 {
		t.Errorf("GPU = %+v, want 2 h at 2.00", rep.GPU)
	}
}

// Without a price, the row has none, and its time is unpriced, not free.
func TestUptimeRowsWithoutASpotPrice(t *testing.T) {
	store, err := meter.OpenSQLite(filepath.Join(t.TempDir(), "usage.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	cloud := awsfake.New(testRegion)
	cloud.SpotHistory = []ec2types.SpotPrice{}
	t0 := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)
	rec := &uptimeRecorder{store: store, stack: "dev", clients: cloud.Clients(), logger: slog.New(slog.DiscardHandler),
		now: func() time.Time { return t0.Add(time.Hour) }}
	rec.record(t.Context(), []asg.Instance{{Instance: awsx.Instance{ID: "i-1", Type: "g7e.2xlarge", AZ: "ca-central-1a"}, Launch: t0}})
	rows, _ := store.Uptimes(t.Context(), meter.Filter{Stack: "dev"})
	rep := meter.Summarize("dev", t0, t0.Add(time.Hour), meter.ByNone, meter.Prices{}, nil, rows)
	if len(rows) != 1 || rows[0].SpotPrice != 0 || rep.GPU.UnpricedHours != 1 || rep.TotalCostUSD != nil {
		t.Errorf("rows = %+v, GPU = %+v", rows, rep.GPU)
	}
}
