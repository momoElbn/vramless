package main

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/momoElbn/vramless/internal/awsx"
	"github.com/momoElbn/vramless/internal/catalog"
	"github.com/momoElbn/vramless/internal/config"
	"github.com/momoElbn/vramless/internal/meter"
	"github.com/momoElbn/vramless/internal/pricing"
)

// priceMaxAge is how old the catalog's prices may be before `cost` says they
// may have changed.
const priceMaxAge = 90 * 24 * time.Hour

// addFixedCosts adds what the stack costs apart from tokens and Spot time:
// the disk and the public address while the GPU ran, and the weights in S3.
// It reads the models bucket's size and the AWS Price List, so it is best
// effort: without a GPU, credentials or a price, the report goes without it.
func addFixedCosts(ctx context.Context, env cloudEnv, load catalogLoader, stack config.Stack, rep *meter.Report) {
	if env.aws == nil || stack.NoGPU() {
		return
	}
	model, err := findModel(load, stack.Model)
	if err != nil {
		return
	}
	cat, err := load()
	if err != nil {
		return
	}
	rootGB := cat.GPUProfiles[model.GPUProfile].RootGB
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	clients, err := env.aws(ctx, stack.Region)
	if err != nil {
		return
	}
	account, err := awsx.Account(ctx, clients.STS)
	if err != nil {
		return
	}
	bucket := awsx.Bucket{S3: clients.S3, Name: awsx.BucketName(account, stack.Region), Account: account}
	gb, err := bucket.SizeGB(ctx)
	if err != nil {
		return
	}
	p := pricing.Fixed(ctx, clients)
	rep.WithFixed(rootGB, gb, meter.FixedPrices{DiskPerGBMonth: p.DiskPerGBMonth, IPv4PerHour: p.IPv4PerHour, StoragePerGBMonth: p.S3PerGBMonth})
}

// priceWarnings say which of the report's model prices the catalog read more
// than 90 days before now.
func priceWarnings(cat *catalog.Catalog, prices meter.Prices, now time.Time) []string {
	dates := map[string]string{}
	names := func(p meter.Prices) {
		if p.Profile == "" || p.Profile == "OpenRouter" || p.Profile == "your API" { // read now, or not the catalog's
			return
		}
		if fb, ok := cat.Fallbacks[p.Fallback]; ok {
			dates[p.Fallback] = fb.PriceDate
		}
	}
	names(prices)
	for _, b := range prices.Backups {
		names(b)
	}
	if prices.Hybrid != nil {
		names(*prices.Hybrid)
	}
	stale := meter.StalePrices(dates, now, priceMaxAge)
	var out []string
	for _, name := range slices.Sorted(mapKeys(stale)) {
		out = append(out, fmt.Sprintf("The catalog's prices for %s were read on %s, more than 90 days ago; Bedrock's may have changed, so the token costs may be off.", name, stale[name]))
	}
	return out
}

func mapKeys[M ~map[K]V, K comparable, V any](m M) func(yield func(K) bool) {
	return func(yield func(K) bool) {
		for k := range m {
			if !yield(k) {
				return
			}
		}
	}
}

// fixedLine is the fixed costs in one line for the plain output.
func fixedLine(f meter.Fixed) string {
	s := fmt.Sprintf("Fixed: %s: %s disk (%d GiB, while the GPU ran), %s public IPv4, %s for %.1f GB of weights in S3",
		money(&f.CostUSD), money(&f.DiskUSD), f.DiskGB, money(&f.IPv4USD), money(&f.StorageUSD), f.StorageGB)
	if !f.Complete {
		s += "; a price couldn't be read, so this is a floor"
	}
	return s + "."
}
