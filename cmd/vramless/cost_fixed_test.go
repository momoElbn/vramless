package main

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	pricelist "github.com/aws/aws-sdk-go-v2/service/pricing"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	s3types "github.com/aws/aws-sdk-go-v2/service/s3/types"

	"github.com/momoElbn/vramless/internal/awsx"
	"github.com/momoElbn/vramless/internal/awsx/awsfake"
	"github.com/momoElbn/vramless/internal/catalog"
	"github.com/momoElbn/vramless/internal/meter"
)

// sizedBucket is a models bucket of two objects, 30 GB and 20 GB.
type sizedBucket struct{ awsx.S3 }

func (sizedBucket) ListObjectVersions(context.Context, *s3.ListObjectVersionsInput, ...func(*s3.Options)) (*s3.ListObjectVersionsOutput, error) {
	return &s3.ListObjectVersionsOutput{Versions: []s3types.ObjectVersion{{Size: aws.Int64(30e9)}, {Size: aws.Int64(20e9)}}}, nil
}

// priceList answers the Price List with made-up round prices, not AWS's.
type priceList struct{}

func (priceList) GetProducts(_ context.Context, in *pricelist.GetProductsInput, _ ...func(*pricelist.Options)) (*pricelist.GetProductsOutput, error) {
	doc := func(usage string, tiers ...[2]string) string {
		dims := ""
		for i, t := range tiers {
			if i > 0 {
				dims += ","
			}
			dims += fmt.Sprintf(`"d%d":{"beginRange":%q,"pricePerUnit":{"USD":%q}}`, i, t[0], t[1])
		}
		return fmt.Sprintf(`{"product":{"attributes":{"usagetype":%q}},"terms":{"OnDemand":{"t":{"priceDimensions":{%s}}}}}`, usage, dims)
	}
	switch aws.ToString(in.ServiceCode) {
	case "AmazonEC2":
		return &pricelist.GetProductsOutput{PriceList: []string{doc("CAN1-EBS:VolumeUsage.gp3", [2]string{"0", "0.10"})}}, nil
	case "AmazonVPC":
		return &pricelist.GetProductsOutput{PriceList: []string{doc("CAN1-PublicIPv4:InUseAddress", [2]string{"0", "0.01"})}}, nil
	default: // S3 prices by tier: the first one is a small bucket's
		return &pricelist.GetProductsOutput{PriceList: []string{doc("CAN1-TimedStorage-ByteHrs", [2]string{"51200", "0.02"}, [2]string{"0", "0.03"})}}, nil
	}
}

func TestCostAddsFixedCosts(t *testing.T) {
	cloud := awsfake.New("ca-central-1")
	clients := cloud.Clients()
	clients.S3, clients.Pricing = sizedBucket{}, priceList{}
	env := cloudEnv{aws: func(context.Context, string) (*awsx.Clients, error) { return clients, nil }}

	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home) // where Windows looks for it
	seedUsage(t, home)
	withModel := func() (*catalog.Catalog, error) {
		c, err := priced(1, 2)()
		c.Models = []catalog.Model{{ID: "qwen4-35b", GPUProfile: "g"}}
		c.GPUProfiles = map[string]catalog.GPUProfile{"g": {RootGB: 250}}
		return c, err
	}
	out, err := runCostOn(t, env, withModel)
	if err != nil {
		t.Fatal(err)
	}
	// The fixture's 2 GPU hours: a 250 GiB disk at $0.10 a GB-month, an address at $0.01 an hour, and 50 GB of
	// weights at the first S3 tier ($0.03 a GB-month, not $0.02) for the 7 days of the span.
	for _, want := range []string{
		"Fixed: $0.4337: $0.0685 disk (250 GiB, while the GPU ran), $0.0200 public IPv4, $0.3452 for 50.0 GB of weights in S3.",
		"Total with fixed: $5.4137",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in:\n%s", want, out)
		}
	}
}

func TestPriceWarnings(t *testing.T) {
	cat := &catalog.Catalog{Fallbacks: map[string]catalog.Fallback{
		"old":   {PriceDate: "2026-06-01"},
		"fresh": {PriceDate: "2026-12-01"},
	}}
	now := time.Date(2026, 12, 17, 0, 0, 0, 0, time.UTC)
	prices := meter.Prices{Fallback: "old", Profile: "us.x", Hybrid: &meter.Prices{Fallback: "fresh", Profile: "us.y"},
		Backups: map[string]meter.Prices{"openrouter-ish": {Fallback: "old", Profile: "OpenRouter"}}}
	got := priceWarnings(cat, prices, now)
	if len(got) != 1 || !strings.Contains(got[0], "old") || !strings.Contains(got[0], "2026-06-01") {
		t.Errorf("warnings = %q, want one for the old catalog price only", got)
	}
	if got := priceWarnings(cat, meter.Prices{Fallback: "fresh", Profile: "us.y"}, now); len(got) != 0 {
		t.Errorf("a price read 16 days ago warns: %q", got)
	}
	if got := priceWarnings(cat, meter.Prices{Fallback: "old", Profile: "your API"}, now); len(got) != 0 {
		t.Errorf("your own API's price is not the catalog's: %q", got)
	}
}
