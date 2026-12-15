package pricing_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	ec2types "github.com/aws/aws-sdk-go-v2/service/ec2/types"

	"github.com/momoElbn/vramless/internal/awsx/awsfake"
	"github.com/momoElbn/vramless/internal/pricing"
)

// priceDoc is a Price List document as AWS sends it, with a made-up price.
func priceDoc(usage, usd string) string {
	return fmt.Sprintf(`{"product":{"attributes":{"usagetype":%q}},"terms":{"OnDemand":{"T1":{"priceDimensions":{"D1":{"unit":"x","pricePerUnit":{"USD":%q}}}}}}}`, usage, usd)
}

// pricedCloud is a fake region with made-up prices; none of them is a real one.
func pricedCloud() *awsfake.Cloud {
	c := awsfake.New("ca-central-1")
	c.SpotPrices = map[string]map[string]string{
		"m7i.xlarge":  {"ca-central-1a": "0.30", "ca-central-1b": "0.20"},
		"m6i.xlarge":  {"ca-central-1d": "0.10"},
		"g7e.2xlarge": {"ca-central-1a": "9.00"}, // not asked for
	}
	c.PriceList = map[string][]string{
		"AmazonEC2": {
			priceDoc("CAN1-EBS:VolumeUsage.MULTI_AZ_1.gp3", "2.00"),
			priceDoc("CAN1-EBS:VolumeUsage.gp3", "1.00"),
		},
		"AmazonVPC": {
			priceDoc("CAN1-PublicIPv4:IdleAddress", "7.00"),
			priceDoc("CAN1-PublicIPv4:InUseAddress", "0.01"),
		},
	}
	return c
}

func TestCurrentPrices(t *testing.T) {
	c := pricedCloud()
	p, err := pricing.Now(t.Context(), c.Clients(), []string{"m7i.xlarge", "m6i.xlarge"})
	if err != nil {
		t.Fatal(err)
	}
	want := pricing.Prices{SpotLow: 0.10, SpotHigh: 0.30, DiskPerGBMonth: 1.00, IPv4PerHour: 0.01}
	if p != want {
		t.Errorf("prices = %+v, want %+v", p, want)
	}
}

func TestCurrentPricesWithoutASpotPrice(t *testing.T) {
	c := pricedCloud()
	_, err := pricing.Now(t.Context(), c.Clients(), []string{"c7i.xlarge"})
	if !errors.Is(err, pricing.ErrNoSpotPrice) {
		t.Errorf("err = %v, want ErrNoSpotPrice", err)
	}
	c.Errors["DescribeSpotPriceHistory"] = errors.New("denied")
	if _, err := pricing.Now(t.Context(), c.Clients(), []string{"m7i.xlarge"}); err == nil {
		t.Error("a failed Spot price read gave prices")
	}
}

func TestCurrentPricesWithoutThePriceList(t *testing.T) {
	c := pricedCloud()
	c.Errors["GetProducts"] = errors.New("pricing:GetProducts denied")
	p, err := pricing.Now(t.Context(), c.Clients(), []string{"m7i.xlarge"})
	if err != nil {
		t.Fatal(err)
	}
	if p.SpotHigh != 0.30 || p.DiskPerGBMonth != 0 || p.IPv4PerHour != 0 {
		t.Errorf("prices = %+v: want the Spot price only", p)
	}
}

// The price an instance launched at runs at: the last change before then, in
// its own zone. The prices are made up.
func TestSpotAt(t *testing.T) {
	c := awsfake.New("ca-central-1")
	at := func(h int) *time.Time { v := time.Date(2026, 12, 15, h, 0, 0, 0, time.UTC); return &v }
	entry := func(az, price string, h int) ec2types.SpotPrice {
		return ec2types.SpotPrice{InstanceType: "g7e.2xlarge", AvailabilityZone: aws.String(az), SpotPrice: aws.String(price), Timestamp: at(h)}
	}
	c.SpotHistory = []ec2types.SpotPrice{
		entry("ca-central-1a", "1.10", 8), entry("ca-central-1a", "1.20", 10), entry("ca-central-1a", "1.30", 14),
		entry("ca-central-1b", "9.99", 9),
	}
	got, err := pricing.SpotAt(t.Context(), c, "g7e.2xlarge", "ca-central-1a", *at(12))
	if err != nil || got != 1.20 {
		t.Errorf("SpotAt = %v, %v; want 1.20", got, err)
	}
	if _, err := pricing.SpotAt(t.Context(), c, "g7e.2xlarge", "ca-central-1a", *at(7)); !errors.Is(err, pricing.ErrNoSpotPrice) {
		t.Errorf("before any price: err = %v", err)
	}
	c.Errors["DescribeSpotPriceHistory"] = errors.New("denied")
	if _, err := pricing.SpotAt(t.Context(), c, "g7e.2xlarge", "ca-central-1a", *at(12)); err == nil || !strings.Contains(err.Error(), "denied") {
		t.Errorf("err = %v", err)
	}
}
