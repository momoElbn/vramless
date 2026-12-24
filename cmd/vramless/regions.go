package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"strings"
	"sync"

	"github.com/spf13/cobra"

	"github.com/momoElbn/vramless/internal/awsx"
	"github.com/momoElbn/vramless/internal/catalog"
	"github.com/momoElbn/vramless/internal/config"
	"github.com/momoElbn/vramless/internal/pricing"
	"github.com/momoElbn/vramless/internal/ui"
	"github.com/momoElbn/vramless/internal/version"
)

// regionPlaces says where each Region is, for people who don't know the codes.
var regionPlaces = map[string]string{
	"ca-central-1": "Canada (Montreal)",
	"us-east-1":    "US (Virginia)",
	"us-east-2":    "US (Ohio)",
	"us-west-2":    "US (Oregon)",
}

// checkRegion refuses a Region Vramless doesn't offer.
func checkRegion(region string) error {
	if !slices.Contains(config.Regions, region) {
		return fmt.Errorf("--region %q: use one of %s", region, strings.Join(config.Regions, ", "))
	}
	return nil
}

// regionScore is one GPU type in one Region.
type regionScore struct {
	Region string `json:"region"`
	// Score is AWS's Spot placement score, 1 to 10, of the Region's best zone;
	// 0 when AWS gave none.
	Score int    `json:"score"`
	Zone  string `json:"zone,omitempty"`
	// SpotLow and SpotHigh are USD an hour now; nil when unknown.
	SpotLow  *float64 `json:"spot_low"`
	SpotHigh *float64 `json:"spot_high"`
}

// gpuScores is one GPU type of a tier in every Region.
type gpuScores struct {
	InstanceType string        `json:"instance_type"`
	Regions      []regionScore `json:"regions"`
}

// tierScores are a tier's GPU types.
type tierScores struct {
	Tier string `json:"tier"`
	// VCPUs is the quota its smallest GPU type needs; 0 when unknown.
	VCPUs int32       `json:"vcpus"`
	GPUs  []gpuScores `json:"gpus"`
}

// best is the tier's best score in a Region.
func (t tierScores) best(region string) int {
	n := 0
	for _, g := range t.GPUs {
		for _, r := range g.Regions {
			if r.Region == region {
				n = max(n, r.Score)
			}
		}
	}
	return n
}

// regionQuota is the account's GPU Spot quota in a Region.
type regionQuota struct {
	Region string `json:"region"`
	Place  string `json:"place"`
	VCPUs  *int32 `json:"spot_quota_vcpus"` // nil when it couldn't be read
	Asked  int32  `json:"requested_vcpus,omitempty"`
	// EnoughFor are the tiers it is enough for.
	EnoughFor []string `json:"enough_for"`
	URL       string   `json:"quota_url"`
}

// regionsView is what `vramless scores` shows; --json prints it.
type regionsView struct {
	Tiers  []tierScores  `json:"tiers"`
	Quotas []regionQuota `json:"quotas"`
}

// readRegions asks AWS for the score, price and quota of every tier's GPUs in
// every Region. It reads only. A price or quota that can't be read is left
// out; scores that can't be read are an error, as they are the point.
func readRegions(ctx context.Context, env cloudEnv, cat *catalog.Catalog) (regionsView, error) {
	var v regionsView
	home, err := env.awsClients(ctx, config.Regions[0])
	if err != nil {
		return v, err
	}
	for _, t := range catalog.Tiers {
		ts := tierScores{Tier: string(t)}
		var types []string
		for _, m := range tierModels(cat, t) {
			for _, it := range m.InstanceTypes {
				if !slices.Contains(types, it) {
					types = append(types, it)
				}
			}
		}
		if len(types) == 0 {
			continue
		}
		for _, it := range types {
			g := gpuScores{InstanceType: it}
			for _, r := range config.Regions {
				g.Regions = append(g.Regions, regionScore{Region: r})
			}
			ts.GPUs = append(ts.GPUs, g)
		}
		if n, err := awsx.SmallestVCPUs(ctx, home.EC2, types); err == nil {
			ts.VCPUs = n
		}
		v.Tiers = append(v.Tiers, ts)
	}

	var wg sync.WaitGroup
	slots := make(chan struct{}, 4)
	do := func(f func()) {
		wg.Go(func() {
			slots <- struct{}{}
			defer func() { <-slots }()
			f()
		})
	}
	var mu sync.Mutex
	var failed error
	regional := make([]*awsx.Clients, len(config.Regions))
	v.Quotas = make([]regionQuota, len(config.Regions))
	for i, r := range config.Regions {
		if regional[i], err = env.awsClients(ctx, r); err != nil {
			return v, err
		}
		v.Quotas[i] = regionQuota{Region: r, Place: regionPlaces[r], EnoughFor: []string{}, URL: awsx.GPUSpotQuotaURL(r)}
		do(func() {
			q := &v.Quotas[i]
			vcpus, asked, err := awsx.GPUSpotQuota(ctx, regional[i])
			if err != nil {
				return
			}
			q.VCPUs, q.Asked = &vcpus, asked
			for _, t := range v.Tiers {
				if t.VCPUs > 0 && vcpus >= t.VCPUs {
					q.EnoughFor = append(q.EnoughFor, t.Tier)
				}
			}
		})
	}
	for _, t := range v.Tiers {
		for _, g := range t.GPUs {
			do(func() {
				scores, err := awsx.SpotPlacements(ctx, home.EC2, config.Regions, []string{g.InstanceType})
				if err != nil {
					mu.Lock()
					defer mu.Unlock()
					failed = err
					return
				}
				for i := range g.Regions {
					s := scores[g.Regions[i].Region]
					g.Regions[i].Score, g.Regions[i].Zone = s.Best, s.AZ
				}
			})
		}
	}
	wg.Wait() // the prices go into the same rows
	for _, t := range v.Tiers {
		for _, g := range t.GPUs {
			for i := range g.Regions {
				do(func() {
					if low, high, err := pricing.SpotNow(ctx, regional[i].EC2, []string{g.InstanceType}); err == nil && high > 0 {
						g.Regions[i].SpotLow, g.Regions[i].SpotHigh = &low, &high
					}
				})
			}
		}
	}
	wg.Wait()
	return v, failed
}

func newScoresCmd(load catalogLoader, env cloudEnv) *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "scores",
		Short: "Compare the regions: each tier's GPUs, their Spot score and price, and your quota",
		Long: `Compare the AWS regions Vramless runs in, to choose where your GPU goes.

For each GPU type of each tier it shows AWS's Spot placement score in the
region's best zone, from 1 (AWS is unlikely to have one for you) to 10 (very
likely), and the Spot price an hour now. Scores are AWS's estimate at this
moment, not a promise, and they change during the day.

Then it shows your account's Spot quota for these GPUs in each region. A new
account often has 0 in a region, and AWS answers a request to raise it in
minutes to days, so ask before you need it.

Choose a region with ` + "`vramless init --region <region>`" + `. A region with low scores
still works, with longer waits: choose it when your data has to stay in its
country. The Premium tier is worth comparing there, as its GPUs are others than
the Team tier's.

It reads AWS and changes nothing.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runScores(cmd.Context(), cmd.OutOrStdout(), load, env, asJSON)
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "print the scores as JSON")
	return cmd
}

func runScores(ctx context.Context, out io.Writer, load catalogLoader, env cloudEnv, asJSON bool) error {
	cat, err := load()
	if err != nil {
		return err
	}
	if asJSON {
		v, err := readRegions(ctx, env, cat)
		if err != nil {
			return err
		}
		enc := json.NewEncoder(out)
		enc.SetIndent("", "  ")
		return enc.Encode(v)
	}
	u := env.output(out)
	defer u.Stop()
	u.Headline(version.Get().Short())
	step := u.Step(sayer(u)("Reading the scores", "Reading the scores from AWS..."))
	v, err := readRegions(ctx, env, cat)
	step.Hide()
	if err != nil {
		return err
	}
	printScores(out, u, v)
	return nil
}

// printScores shows a view: a box per tier, then the account's quotas when the
// view has them.
func printScores(out io.Writer, u *ui.UI, v regionsView) {
	fmt.Fprintf(out, "Will AWS have a Spot GPU for you? From 1 (unlikely) to 10 (very likely), and the price an hour now\n\n")
	for _, t := range v.Tiers {
		u.Box(strings.ToUpper(t.Tier[:1])+t.Tier[1:], tableLines(func(tab io.Writer) {
			fmt.Fprintf(tab, "GPU\t%s\n", strings.Join(config.Regions, "\t"))
			for _, g := range t.GPUs {
				fmt.Fprint(tab, g.InstanceType)
				for _, r := range g.Regions {
					fmt.Fprintf(tab, "\t%s", scoreCell(r))
				}
				fmt.Fprintln(tab)
			}
		})...)
		fmt.Fprintln(out)
	}
	if len(v.Quotas) > 0 {
		printQuotas(u, v)
		fmt.Fprintln(out)
	}
	u.Notef("Scores change during the day. Choose a region: `vramless init --region <region>`")
	u.Notef("In ca-central-1 your GPU and what you send it stay in Canada.")
	u.Notef("Frontier models may run elsewhere: `--fallback off` turns them off.")
}

// printQuotas shows the account's GPU Spot quota in each Region, and where to
// ask for more.
func printQuotas(u *ui.UI, v regionsView) {
	lines := tableLines(func(tab io.Writer) {
		fmt.Fprintln(tab, "REGION\tWHERE\tQUOTA\tENOUGH FOR")
		for _, q := range v.Quotas {
			enough := strings.Join(q.EnoughFor, ", ")
			if enough == "" {
				enough = "no tier yet"
			}
			fmt.Fprintf(tab, "%s\t%s\t%s\t%s\n", q.Region, q.Place, quotaText(q), enough)
		}
	})
	first := true
	for _, q := range v.Quotas {
		if q.VCPUs == nil || q.Asked > 0 || len(q.EnoughFor) == len(v.Tiers) {
			continue
		}
		if first {
			lines, first = append(lines, "", "To ask AWS for more:"), false
		}
		lines = append(lines, "  "+q.URL)
	}
	u.Box("Your Spot quota for these GPUs", lines...)
}

// scoreCell is a GPU's score and price in one Region.
func scoreCell(r regionScore) string {
	score := "-"
	if r.Score > 0 {
		score = fmt.Sprint(r.Score)
	}
	if r.SpotHigh == nil {
		return score
	}
	return score + " · " + moneyRange(*r.SpotLow, *r.SpotHigh)
}

func quotaText(q regionQuota) string {
	switch {
	case q.VCPUs == nil:
		return "not read"
	case q.Asked > 0:
		return fmt.Sprintf("%d vCPUs, %d asked", *q.VCPUs, q.Asked)
	}
	return fmt.Sprintf("%d vCPUs", *q.VCPUs)
}

// askRegion is a new stack's first question: where its GPU runs. Changing it
// later means a new stack, so it is asked before anything else.
func askRegion(ctx context.Context, u *ui.UI, ask *asker, env cloudEnv, cat *catalog.Catalog, def string) (string, error) {
	step := u.Step(sayer(u)("Comparing the regions", "Comparing the regions..."))
	v, err := readRegions(ctx, env, cat)
	step.Hide()
	if err != nil {
		// Without the scores the regions can still be told apart.
		u.Detailf("the Spot scores couldn't be read: %v", err)
	}
	options := make([]ui.Option, 0, len(config.Regions))
	for _, r := range config.Regions {
		label := regionPlaces[r] + " · " + r
		var scores []string
		for _, t := range v.Tiers {
			if n := t.best(r); n > 0 {
				scores = append(scores, fmt.Sprintf("%s %d", t.Tier, n))
			}
		}
		if len(scores) > 0 {
			label += " · Spot score out of 10: " + strings.Join(scores, ", ")
		}
		options = append(options, ui.Option{Label: label, Value: r})
	}
	return ask.selectWithDescription("Where should your GPU run?", options, def, func(region string) string {
		var says []string
		if catalog.Country(region) == "ca" {
			says = append(says, "Your GPU and what you send it stay in Canada.")
		}
		for _, q := range v.Quotas {
			if q.Region == region && q.VCPUs != nil && len(q.EnoughFor) == 0 && len(v.Tiers) > 0 {
				says = append(says, fmt.Sprintf("Your Spot quota there is %s: AWS has to raise it before a GPU can start.", quotaText(q)))
			}
		}
		return strings.Join(says, " ")
	})
}
