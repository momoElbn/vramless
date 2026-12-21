// Package pricing reads what AWS charges now for what a stack runs: the Spot
// price of its instance types, and the prices of its disk and public address
// from the AWS Price List. No price is written in this code.
package pricing

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	ec2types "github.com/aws/aws-sdk-go-v2/service/ec2/types"
	pricelist "github.com/aws/aws-sdk-go-v2/service/pricing"
	pricingtypes "github.com/aws/aws-sdk-go-v2/service/pricing/types"

	"github.com/momoElbn/vramless/internal/awsx"
)

// Prices are what AWS charges now, in USD, for what a stack runs while the
// instance is up. They come from AWS at run time, never from this code.
type Prices struct {
	// SpotLow and SpotHigh are the lowest and highest Spot price per hour
	// now, over the instance types and the region's zones.
	SpotLow, SpotHigh float64
	// DiskPerGBMonth is the price of gp3 storage; 0 when it couldn't be read.
	DiskPerGBMonth float64
	// IPv4PerHour is the price of an in-use public IPv4 address; 0 when it
	// couldn't be read.
	IPv4PerHour float64
	// S3PerGBMonth is the price of S3 standard storage, read by Fixed only.
	S3PerGBMonth float64
}

// ErrNoSpotPrice is returned when AWS has no current Spot price for any of
// the instance types.
var ErrNoSpotPrice = errors.New("AWS has no current Spot price for these instance types")

// Now reads the Spot prices of types in the region, and the prices
// of the disk and the public address from the Price List. Without a Spot price
// there is nothing to estimate, so that is an error; the other two are left at
// 0 when the Price List can't be read.
func Now(ctx context.Context, c *awsx.Clients, types []string) (Prices, error) {
	var p Prices
	low, high, err := spotPrices(ctx, c.EC2, types)
	if err != nil {
		return p, err
	}
	p.SpotLow, p.SpotHigh = low, high
	if c.Pricing == nil {
		return p, nil
	}
	p.DiskPerGBMonth, _ = listPrice(ctx, c.Pricing, "AmazonEC2", c.Region, "EBS:VolumeUsage.gp3",
		filter("productFamily", "Storage"), filter("volumeApiName", "gp3"))
	p.IPv4PerHour, _ = listPrice(ctx, c.Pricing, "AmazonVPC", c.Region, "PublicIPv4:InUseAddress",
		filter("group", "VPCPublicIPv4Address"))
	return p, nil
}

// Fixed reads the prices of what a stack costs while it exists and runs: the
// disk, the public address and S3 storage. A price that can't be read is 0.
func Fixed(ctx context.Context, c *awsx.Clients) Prices {
	var p Prices
	if c.Pricing == nil {
		return p
	}
	p.DiskPerGBMonth, _ = listPrice(ctx, c.Pricing, "AmazonEC2", c.Region, "EBS:VolumeUsage.gp3",
		filter("productFamily", "Storage"), filter("volumeApiName", "gp3"))
	p.IPv4PerHour, _ = listPrice(ctx, c.Pricing, "AmazonVPC", c.Region, "PublicIPv4:InUseAddress",
		filter("group", "VPCPublicIPv4Address"))
	p.S3PerGBMonth, _ = listPrice(ctx, c.Pricing, "AmazonS3", c.Region, "TimedStorage-ByteHrs",
		filter("productFamily", "Storage"), filter("volumeType", "Standard"))
	return p
}

// SpotAt is the Spot price per hour, in USD, of an instance type in a zone at
// a moment: what an instance launched then runs at. AWS keeps 90 days of
// history.
func SpotAt(ctx context.Context, c awsx.EC2, instanceType, zone string, at time.Time) (float64, error) {
	out, err := c.DescribeSpotPriceHistory(ctx, &ec2.DescribeSpotPriceHistoryInput{
		InstanceTypes:       []ec2types.InstanceType{ec2types.InstanceType(instanceType)},
		AvailabilityZone:    aws.String(zone),
		ProductDescriptions: []string{"Linux/UNIX"},
		StartTime:           aws.Time(at),
		EndTime:             aws.Time(at),
	})
	if err != nil {
		return 0, fmt.Errorf("read the Spot price of %s in %s: %w", instanceType, zone, err)
	}
	for _, h := range out.SpotPriceHistory {
		if string(h.InstanceType) != instanceType || aws.ToString(h.AvailabilityZone) != zone {
			continue
		}
		if v, err := strconv.ParseFloat(aws.ToString(h.SpotPrice), 64); err == nil && v > 0 {
			return v, nil
		}
	}
	return 0, fmt.Errorf("%w: %s in %s at %s", ErrNoSpotPrice, instanceType, zone, at.UTC().Format(time.RFC3339))
}

// SpotNow returns the lowest and highest Spot price per hour in effect now
// over types, without the Price List reads Now makes: what a picker shows
// beside a model, where only the Spot price matters.
func SpotNow(ctx context.Context, c awsx.EC2, types []string) (low, high float64, err error) {
	return spotPrices(ctx, c, types)
}

// spotPrices returns the lowest and highest Spot price in effect now.
func spotPrices(ctx context.Context, c awsx.EC2, types []string) (low, high float64, err error) {
	its := make([]ec2types.InstanceType, len(types))
	for i, t := range types {
		its[i] = ec2types.InstanceType(t)
	}
	now := time.Now()
	out, err := c.DescribeSpotPriceHistory(ctx, &ec2.DescribeSpotPriceHistoryInput{
		InstanceTypes:       its,
		ProductDescriptions: []string{"Linux/UNIX"},
		StartTime:           aws.Time(now),
		EndTime:             aws.Time(now),
	})
	if err != nil {
		return 0, 0, fmt.Errorf("read the Spot prices: %w", err)
	}
	found := false
	for _, h := range out.SpotPriceHistory {
		v, err := strconv.ParseFloat(aws.ToString(h.SpotPrice), 64)
		if err != nil || v <= 0 {
			continue
		}
		if !found || v < low {
			low = v
		}
		if !found || v > high {
			high = v
		}
		found = true
	}
	if !found {
		return 0, 0, ErrNoSpotPrice
	}
	return low, high, nil
}

func filter(field, value string) pricingtypes.Filter {
	return pricingtypes.Filter{Type: pricingtypes.FilterTypeTermMatch, Field: aws.String(field), Value: aws.String(value)}
}

// listPrice is the on-demand USD price of the region's product whose usage
// type ends with usage ("EBS:VolumeUsage.gp3": the usage types start with a
// code of the region).
func listPrice(ctx context.Context, c awsx.Pricing, service, region, usage string, filters ...pricingtypes.Filter) (float64, error) {
	out, err := c.GetProducts(ctx, &pricelist.GetProductsInput{
		ServiceCode: aws.String(service),
		Filters:     append(filters, filter("regionCode", region)),
		MaxResults:  aws.Int32(100),
	})
	if err != nil {
		return 0, fmt.Errorf("read the price list: %w", err)
	}
	for _, doc := range out.PriceList {
		var p struct {
			Product struct {
				Attributes map[string]string `json:"attributes"`
			} `json:"product"`
			Terms struct {
				OnDemand map[string]struct {
					PriceDimensions map[string]struct {
						BeginRange   string            `json:"beginRange"`
						PricePerUnit map[string]string `json:"pricePerUnit"`
					} `json:"priceDimensions"`
				} `json:"OnDemand"`
			} `json:"terms"`
		}
		if json.Unmarshal([]byte(doc), &p) != nil || !strings.HasSuffix(p.Product.Attributes["usagetype"], usage) {
			continue
		}
		// Tiered products (S3's) list one price per range of usage: the
		// first tier's is the one a small bucket pays.
		best, bestFrom := 0.0, math.Inf(1)
		for _, term := range p.Terms.OnDemand {
			for _, dim := range term.PriceDimensions {
				v, err := strconv.ParseFloat(dim.PricePerUnit["USD"], 64)
				if err != nil || v <= 0 {
					continue
				}
				from, err := strconv.ParseFloat(dim.BeginRange, 64)
				if err != nil {
					from = 0
				}
				if from < bestFrom {
					best, bestFrom = v, from
				}
			}
		}
		if best > 0 {
			return best, nil
		}
	}
	return 0, fmt.Errorf("the price list has no %s in %s", usage, region)
}
