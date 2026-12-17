package meter

import "time"

// hoursPerMonth is the month AWS bills a GB-month price over.
const hoursPerMonth = 730

// FixedPrices are the AWS prices of what a stack costs apart from tokens and
// Spot time. Zero means the price couldn't be read.
type FixedPrices struct {
	DiskPerGBMonth    float64 // gp3
	IPv4PerHour       float64 // an in-use public IPv4 address
	StoragePerGBMonth float64 // S3 standard
}

// Fixed is what the stack costs that no request causes: the instance's disk
// and public address while it runs, and the model weights in S3 for the whole
// span. They are not in Report.TotalCostUSD, which stays the tokens plus the
// Spot time; TotalWithFixedUSD is that total plus these, the figure to
// compare with the AWS bill.
type Fixed struct {
	// DiskGB is the instance's root volume; StorageGB the models bucket's size.
	DiskGB    int     `json:"disk_gb"`
	StorageGB float64 `json:"storage_gb"`
	// DiskUSD and IPv4USD are for the hours the instances ran; StorageUSD
	// for the span.
	DiskUSD    float64 `json:"disk_usd"`
	IPv4USD    float64 `json:"ipv4_usd"`
	StorageUSD float64 `json:"storage_usd"`
	CostUSD    float64 `json:"cost_usd"`
	// Complete is false when a price was missing, so CostUSD is a floor.
	Complete bool `json:"complete"`
	// TotalWithFixedUSD is TotalCostUSD plus CostUSD; nil when the total is
	// unknown.
	TotalWithFixedUSD *float64 `json:"total_with_fixed_usd"`
}

// WithFixed adds the fixed costs to the report: the disk and the address for
// the hours the GPU ran, the weights in S3 for the span.
func (rep *Report) WithFixed(diskGB int, storageGB float64, p FixedPrices) {
	f := Fixed{DiskGB: diskGB, StorageGB: storageGB, Complete: p.DiskPerGBMonth > 0 && p.IPv4PerHour > 0 && p.StoragePerGBMonth > 0}
	h := rep.GPU.Hours
	f.DiskUSD = round6(float64(diskGB) * p.DiskPerGBMonth * h / hoursPerMonth)
	f.IPv4USD = round6(h * p.IPv4PerHour)
	f.StorageUSD = round6(storageGB * p.StoragePerGBMonth * rep.Until.Sub(rep.Since).Hours() / hoursPerMonth)
	f.CostUSD = round6(f.DiskUSD + f.IPv4USD + f.StorageUSD)
	if rep.TotalCostUSD != nil {
		t := round6(*rep.TotalCostUSD + f.CostUSD)
		f.TotalWithFixedUSD = &t
	}
	rep.Fixed = &f
}

// StalePrices are the catalog's price dates older than maxAge before now:
// the names of the models, with the date their prices were read. An empty or
// malformed date is not stale (the price may not be known at all).
func StalePrices(dates map[string]string, now time.Time, maxAge time.Duration) map[string]string {
	stale := map[string]string{}
	for name, date := range dates {
		d, err := time.Parse(time.DateOnly, date)
		if err == nil && now.Sub(d) > maxAge {
			stale[name] = date
		}
	}
	return stale
}
